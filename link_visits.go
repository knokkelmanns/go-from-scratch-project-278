package main

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/knokkelmanns/go-from-scratch-project-278/internal/db"
)

type linkVisitResponse struct {
	ID        int64     `json:"id"`
	LinkID    int64     `json:"link_id"`
	CreatedAt time.Time `json:"created_at"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	Status    int32     `json:"status"`
}

type linkVisitHandler struct {
	queries *db.Queries
}

func (h *linkVisitHandler) register(router *gin.Engine) {
	router.GET("/r/:code", h.redirect)
	router.GET("/api/link_visits", h.list)
}

func (h *linkVisitHandler) redirect(c *gin.Context) {
	link, err := h.queries.GetLinkByShortName(c.Request.Context(), c.Param("code"))
	if err != nil {
		respondError(c, err)
		return
	}

	const status = http.StatusFound
	err = h.queries.CreateLinkVisit(c.Request.Context(), db.CreateLinkVisitParams{
		LinkID:    link.ID,
		Ip:        c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
		Referer:   c.Request.Referer(),
		Status:    status,
	})
	if err != nil {
		reportError(c, err)
	}
	c.Redirect(status, link.OriginalUrl)
}

func (h *linkVisitHandler) list(c *gin.Context) {
	limit, offset, ok := parseRange(c)
	if !ok {
		return
	}

	total, err := h.queries.CountLinkVisits(c.Request.Context())
	if err != nil {
		respondError(c, err)
		return
	}
	visits, err := h.queries.ListLinkVisits(c.Request.Context(), db.ListLinkVisitsParams{Limit: limit, Offset: offset})
	if err != nil {
		respondError(c, err)
		return
	}

	response := make([]linkVisitResponse, len(visits))
	for i, visit := range visits {
		response[i] = linkVisitResponse{
			ID:        visit.ID,
			LinkID:    visit.LinkID,
			CreatedAt: visit.CreatedAt.UTC(),
			IP:        visit.Ip,
			UserAgent: visit.UserAgent,
			Status:    visit.Status,
		}
	}
	setContentRange(c, "link_visits", offset, len(visits), total)
	c.JSON(http.StatusOK, response)
}
