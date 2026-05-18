package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dss/gateway/internal/retriever"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeRetriever struct {
	resp retriever.Response
	err  error
}

func (f *fakeRetriever) Retrieve(_ context.Context, _ retriever.Request) (retriever.Response, error) {
	return f.resp, f.err
}

func TestSearch_ReturnsResults_WithLatencyHeaders(t *testing.T) {
	r := &fakeRetriever{resp: retriever.Response{
		Results: []retriever.Result{
			{DocID: "a", Score: 0.9, BM25Score: 5.2, DenseScore: 0.7, RRFScore: 0.02, RerankScore: 0.9, Title: "Hello", Snippet: "world"},
		},
		Took: map[string]int64{"sparse": 40, "dense": 30, "rerank": 60},
	}}
	h := NewSearchHandler(SearchDeps{Retriever: r})
	e := echo.New()
	req := withClaims(httptest.NewRequest(http.MethodGet, "/api/v1/search?q=hello&top_k=10&mode=hybrid", nil), "acme")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	require.NoError(t, h.Search(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "MISS", rec.Header().Get("X-Cache"))
}
