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
	"net/url"
	"regexp"
	"strconv"
	"strings"

	sentrygin "github.com/getsentry/sentry-go/gin"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/knokkelmanns/go-from-scratch-project-278/internal/db"
)

const uniqueViolation = "23505"

var schemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)

type linkRequest struct {
	OriginalURL string `json:"original_url" binding:"required"`
	ShortName   string `json:"short_name"`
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

	if req.ShortName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "short_name is required"})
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

func bindLink(c *gin.Context) (linkRequest, bool) {
	var req linkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "body must be JSON with original_url"})
		return req, false
	}
	if !schemeRe.MatchString(req.OriginalURL) {
		req.OriginalURL = "https://" + req.OriginalURL
	}
	u, err := url.Parse(req.OriginalURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "original_url must be a valid http(s) URL"})
		return req, false
	}
	return req, true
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
		c.JSON(http.StatusConflict, gin.H{"error": "short_name is already taken"})
	default:
		reportError(c, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
	}
}

func reportError(c *gin.Context, err error) {
	log.Printf("%s %s: %v", c.Request.Method, c.Request.URL.Path, err)
	sentrygin.GetHubFromContext(c).CaptureException(err)
}
