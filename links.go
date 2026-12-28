package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	sentrygin "github.com/getsentry/sentry-go/gin"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/knokkelmanns/go-from-scratch-project-278/internal/db"
)

const uniqueViolation = "23505"

var bareHostRe = regexp.MustCompile(`^(localhost|[^\s/?#:@]+\.[^\s/?#:@]+)(:\d+)?([/?#]|$)`)

type createLinkPayload struct {
	OriginalURL string `json:"original_url" binding:"required,url,http_url"`
	ShortName   string `json:"short_name" binding:"omitempty,min=3,max=32"`
}

func init() {
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		v.RegisterTagNameFunc(func(field reflect.StructField) string {
			return field.Tag.Get("json")
		})
	}
}

type linkResponse struct {
	ID          int64  `json:"id"`
	OriginalURL string `json:"original_url"`
	ShortName   string `json:"short_name"`
	ShortURL    string `json:"short_url"`
}

type linkHandler struct {
	queries *db.Queries
	baseURL string
}

func (h *linkHandler) register(router *gin.Engine) {
	links := router.Group("/api/links")
	links.GET("", h.list)
	links.POST("", h.create)
	links.GET("/:id", h.get)
	links.PUT("/:id", h.update)
	links.DELETE("/:id", h.delete)
}

func (h *linkHandler) list(c *gin.Context) {
	limit, offset, ok := parseRange(c)
	if !ok {
		return
	}

	total, err := h.queries.CountLinks(c.Request.Context())
	if err != nil {
		respondError(c, err)
		return
	}
	links, err := h.queries.ListLinks(c.Request.Context(), db.ListLinksParams{Limit: limit, Offset: offset})
	if err != nil {
		respondError(c, err)
		return
	}

	response := make([]linkResponse, len(links))
	for i, link := range links {
		response[i] = h.toResponse(link)
	}
	setContentRange(c, "links", offset, len(links), total)
	c.JSON(http.StatusOK, response)
}

func (h *linkHandler) create(c *gin.Context) {
	req, ok := bindLink(c)
	if !ok {
		return
	}

	params := db.CreateLinkParams{OriginalUrl: req.OriginalURL, ShortName: req.ShortName}
	if req.ShortName == "" {
		params.ShortName = generateShortName()
	}
	link, err := h.queries.CreateLink(c.Request.Context(), params)
	for i := 0; i < 3 && req.ShortName == "" && isUniqueViolation(err); i++ {
		params.ShortName = generateShortName()
		link, err = h.queries.CreateLink(c.Request.Context(), params)
	}
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, h.toResponse(link))
}

func (h *linkHandler) get(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	link, err := h.queries.GetLink(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, h.toResponse(link))
}

func (h *linkHandler) update(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	req, ok := bindLink(c)
	if !ok {
		return
	}

	link, err := h.queries.UpdateLink(c.Request.Context(), db.UpdateLinkParams{
		ID:          id,
		OriginalUrl: req.OriginalURL,
		ShortName:   req.ShortName,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, h.toResponse(link))
}

func (h *linkHandler) delete(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}

	deleted, err := h.queries.DeleteLink(c.Request.Context(), id)
	if err == nil && deleted == 0 {
		err = sql.ErrNoRows
	}
	if err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *linkHandler) toResponse(link db.Link) linkResponse {
	return linkResponse{
		ID:          link.ID,
		OriginalURL: link.OriginalUrl,
		ShortName:   link.ShortName,
		ShortURL:    strings.TrimRight(h.baseURL, "/") + "/r/" + link.ShortName,
	}
}

func parseRange(c *gin.Context) (limit, offset int32, ok bool) {
	raw, exists := c.GetQuery("range")
	if !exists {
		return math.MaxInt32, 0, true
	}
	var bounds []int32
	if err := json.Unmarshal([]byte(raw), &bounds); err != nil || len(bounds) != 2 || bounds[0] < 0 || bounds[1] < bounds[0] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "range must look like [0,9]"})
		return 0, 0, false
	}
	return min(bounds[1]-bounds[0], math.MaxInt32-1) + 1, bounds[0], true
}

func setContentRange(c *gin.Context, unit string, offset int32, count int, total int64) {
	bounds := "*"
	if count > 0 {
		bounds = fmt.Sprintf("%d-%d", offset, int(offset)+count-1)
	}
	c.Header("Content-Range", fmt.Sprintf("%s %s/%d", unit, bounds, total))
}

func parseID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id must be an integer"})
		return 0, false
	}
	return id, true
}

func bindLink(c *gin.Context) (createLinkPayload, bool) {
	var req createLinkPayload
	if err := json.NewDecoder(c.Request.Body).Decode(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return req, false
	}
	if bareHostRe.MatchString(req.OriginalURL) {
		req.OriginalURL = "https://" + req.OriginalURL
	}

	err := binding.Validator.ValidateStruct(&req)
	var validationErrors validator.ValidationErrors
	if errors.As(err, &validationErrors) {
		messages := make(map[string]string, len(validationErrors))
		for _, fieldError := range validationErrors {
			messages[fieldError.Field()] = fieldError.Error()
		}
		respondValidationErrors(c, messages)
		return req, false
	}
	if err != nil {
		respondError(c, err)
		return req, false
	}
	return req, true
}

func respondValidationErrors(c *gin.Context, messages map[string]string) {
	c.JSON(http.StatusUnprocessableEntity, gin.H{"errors": messages})
}

func generateShortName() string {
	return strings.ToLower(rand.Text()[:8])
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == uniqueViolation
}

func respondError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		c.JSON(http.StatusNotFound, gin.H{"error": "link not found"})
	case isUniqueViolation(err):
		respondValidationErrors(c, map[string]string{"short_name": "short name already in use"})
	default:
		reportError(c, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
	}
}

func reportError(c *gin.Context, err error) {
	log.Printf("%s %s: %v", c.Request.Method, c.Request.URL.Path, err)
	sentrygin.GetHubFromContext(c).CaptureException(err)
}
