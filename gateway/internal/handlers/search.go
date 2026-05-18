package handlers

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dss/gateway/internal/auth"
	"github.com/dss/gateway/internal/retriever"
	"github.com/labstack/echo/v4"
)

type RetrieverAPI interface {
	Retrieve(ctx context.Context, req retriever.Request) (retriever.Response, error)
}

type SearchDeps struct {
	Retriever RetrieverAPI
}

type SearchHandler struct{ d SearchDeps }

func NewSearchHandler(d SearchDeps) *SearchHandler { return &SearchHandler{d: d} }

func (h *SearchHandler) Search(c echo.Context) error {
	claims := auth.ClaimsFrom(c)
	if claims == nil {
		return c.JSON(http.StatusUnauthorized, problem(http.StatusUnauthorized, "missing-claims", "no claims"))
	}
	q := c.QueryParam("q")
	if q == "" {
		return c.JSON(http.StatusBadRequest, problem(http.StatusBadRequest, "missing-q", "q required"))
	}
	topK := 10
	if v := c.QueryParam("top_k"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 100 {
			topK = n
		}
	}
	mode := c.QueryParam("mode")
	if mode == "" {
		mode = "hybrid"
	}

	t0 := time.Now()
	resp, err := h.d.Retriever.Retrieve(c.Request().Context(), retriever.Request{
		TenantID: claims.TenantID, Query: q, TopK: topK, Mode: mode,
	})
	took := time.Since(t0).Milliseconds()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, problem(http.StatusInternalServerError, "search-failed", err.Error()))
	}
	c.Response().Header().Set("X-Cache", "MISS")
	c.Response().Header().Set("X-Latency-Total-Ms", strconv.FormatInt(took, 10))
	for stage, ms := range resp.Took {
		c.Response().Header().Set("X-Latency-"+stage+"-Ms", strconv.FormatInt(ms, 10))
	}
	if len(resp.Degraded) > 0 {
		c.Response().Header().Set("X-Degraded", strings.Join(resp.Degraded, ","))
	}
	out := map[string]any{
		"query":   q,
		"took_ms": took,
		"total":   len(resp.Results),
		"results": resultsToJSON(resp.Results),
	}
	return c.JSON(http.StatusOK, out)
}

func resultsToJSON(rs []retriever.Result) []map[string]any {
	out := make([]map[string]any, len(rs))
	for i, r := range rs {
		out[i] = map[string]any{
			"doc_id": r.DocID,
			"score":  r.Score,
			"score_breakdown": map[string]any{
				"bm25":      r.BM25Score,
				"dense_cos": r.DenseScore,
				"rrf":       r.RRFScore,
				"rerank":    r.RerankScore,
			},
			"title":      r.Title,
			"snippet":    r.Snippet,
			"highlights": r.Highlights,
			"metadata":   r.Metadata,
		}
	}
	return out
}
