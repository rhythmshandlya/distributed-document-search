package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/dss/gateway/internal/auth"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

var ErrDocNotFound = errors.New("not found")

type Producer interface {
	Produce(ctx context.Context, key string, value any) error
}

type OSRepo interface {
	Get(ctx context.Context, tenantID, docID string) (map[string]any, error)
}

type TombstoneCache interface {
	SetTombstone(ctx context.Context, tenantID, docID string, ttl time.Duration) error
}

type DocumentsDeps struct {
	Producer Producer
	OSRepo   OSRepo
	Cache    TombstoneCache
}

type DocumentsHandler struct{ d DocumentsDeps }

func NewDocumentsHandler(d DocumentsDeps) *DocumentsHandler {
	return &DocumentsHandler{d: d}
}

type postDocReq struct {
	DocID    string         `json:"doc_id"`
	Title    string         `json:"title"`
	Body     string         `json:"body"`
	Metadata map[string]any `json:"metadata"`
	Wait     bool           `json:"wait_for_indexed"`
}

func (h *DocumentsHandler) Post(c echo.Context) error {
	claims := auth.ClaimsFrom(c)
	if claims == nil {
		return c.JSON(http.StatusUnauthorized, problem(http.StatusUnauthorized, "missing-claims", "no auth claims"))
	}
	var req postDocReq
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, problem(http.StatusBadRequest, "bad-json", err.Error()))
	}
	if req.Title == "" || req.Body == "" {
		return c.JSON(http.StatusBadRequest, problem(http.StatusBadRequest, "missing-fields", "title and body required"))
	}
	if len(req.Body) > 1024*1024 {
		return c.JSON(http.StatusRequestEntityTooLarge, problem(http.StatusRequestEntityTooLarge, "body-too-large", "max 1MB"))
	}
	if req.DocID == "" {
		req.DocID = uuid.NewString()
	}

	payload := map[string]any{
		"op":          "upsert",
		"doc_id":      req.DocID,
		"tenant_id":   claims.TenantID,
		"title":       req.Title,
		"body":        req.Body,
		"metadata":    req.Metadata,
		"received_at": time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err := h.d.Producer.Produce(c.Request().Context(), claims.TenantID, payload); err != nil {
		return c.JSON(http.StatusServiceUnavailable, problem(http.StatusServiceUnavailable, "kafka-down", err.Error()))
	}
	return c.JSON(http.StatusAccepted, map[string]any{
		"doc_id":                     req.DocID,
		"tenant_id":                  claims.TenantID,
		"status":                     "queued",
		"status_url":                 "/api/v1/documents/" + req.DocID,
		"estimated_searchable_in_ms": 1500,
	})
}

func (h *DocumentsHandler) Get(c echo.Context) error {
	claims := auth.ClaimsFrom(c)
	if claims == nil {
		return c.JSON(http.StatusUnauthorized, problem(http.StatusUnauthorized, "missing-claims", "no claims"))
	}
	id := c.Param("id")
	doc, err := h.d.OSRepo.Get(c.Request().Context(), claims.TenantID, id)
	if err != nil {
		return c.JSON(http.StatusNotFound, problem(http.StatusNotFound, "not-found", "document not found"))
	}
	if t, _ := doc["tenant_id"].(string); t != claims.TenantID {
		return c.JSON(http.StatusNotFound, problem(http.StatusNotFound, "not-found", "document not found"))
	}
	return c.JSON(http.StatusOK, doc)
}

func (h *DocumentsHandler) Delete(c echo.Context) error {
	claims := auth.ClaimsFrom(c)
	if claims == nil {
		return c.JSON(http.StatusUnauthorized, problem(http.StatusUnauthorized, "missing-claims", "no claims"))
	}
	id := c.Param("id")
	doc, err := h.d.OSRepo.Get(c.Request().Context(), claims.TenantID, id)
	if err != nil && !errors.Is(err, ErrDocNotFound) {
		return c.JSON(http.StatusInternalServerError, problem(http.StatusInternalServerError, "internal", err.Error()))
	}
	if doc != nil {
		if t, _ := doc["tenant_id"].(string); t != claims.TenantID {
			return c.JSON(http.StatusNotFound, problem(http.StatusNotFound, "not-found", "document not found"))
		}
	}
	if h.d.Cache != nil {
		_ = h.d.Cache.SetTombstone(c.Request().Context(), claims.TenantID, id, 10*time.Second)
	}
	if err := h.d.Producer.Produce(c.Request().Context(), claims.TenantID, map[string]any{
		"op": "delete", "doc_id": id, "tenant_id": claims.TenantID,
	}); err != nil {
		return c.JSON(http.StatusServiceUnavailable, problem(http.StatusServiceUnavailable, "kafka-down", err.Error()))
	}
	return c.JSON(http.StatusAccepted, map[string]any{
		"doc_id": id, "status": "delete_queued",
	})
}

func problem(status int, code, detail string) map[string]any {
	return map[string]any{
		"type":   "https://search.example/errors/" + code,
		"title":  code,
		"status": status,
		"detail": detail,
	}
}
