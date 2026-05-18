package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dss/gateway/internal/auth"
	"github.com/dss/gateway/internal/obs"
	"github.com/dss/gateway/internal/retriever"
	"github.com/labstack/echo/v4"
)

type RetrieverAPI interface {
	Retrieve(ctx context.Context, req retriever.Request) (retriever.Response, error)
}

type SearchCache interface {
	GetJSON(ctx context.Context, key string, out any) (bool, error)
	SetJSON(ctx context.Context, key string, val any, ttl time.Duration) error
}

type SearchDeps struct {
	Retriever RetrieverAPI
	Cache     SearchCache
}

type SearchHandler struct{ d SearchDeps }

func NewSearchHandler(d SearchDeps) *SearchHandler { return &SearchHandler{d: d} }

const searchCacheTTL = 5 * time.Minute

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

	ctx := c.Request().Context()

	cacheKey := searchCacheKey(claims.TenantID, q, mode, topK)
	if h.d.Cache != nil {
		var cached map[string]any
		hit, err := h.d.Cache.GetJSON(ctx, cacheKey, &cached)
		if err == nil && hit {
			obs.CacheHits.WithLabelValues("search_response", "hit").Inc()
			c.Response().Header().Set("X-Cache", "HIT")
			return c.JSON(http.StatusOK, cached)
		}
		obs.CacheHits.WithLabelValues("search_response", "miss").Inc()
	}

	t0 := time.Now()
	resp, err := h.d.Retriever.Retrieve(ctx, retriever.Request{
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
	if h.d.Cache != nil {
		_ = h.d.Cache.SetJSON(ctx, cacheKey, out, searchCacheTTL)
	}
	return c.JSON(http.StatusOK, out)
}

func searchCacheKey(tenantID, q, mode string, topK int) string {
	h := sha256.Sum256([]byte(tenantID + "|" + q + "|" + mode + "|" + strconv.Itoa(topK)))
	return "search:" + hex.EncodeToString(h[:])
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
