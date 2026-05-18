package obs

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
)

func TestMiddleware_IncrementsCounter(t *testing.T) {
	// Use a fresh registry to avoid polluting the global state across tests
	reg := prometheus.NewRegistry()
	reg.MustRegister(SearchRequests, SearchLatency)

	e := echo.New()
	e.Use(Middleware())
	e.GET("/x", func(c echo.Context) error { return c.NoContent(http.StatusOK) })

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x?mode=hybrid", nil))
	assert.Equal(t, http.StatusOK, rec.Code)

	got := testutil.ToFloat64(SearchRequests.WithLabelValues("/x", "hybrid", "200"))
	assert.Equal(t, float64(1), got)
}
