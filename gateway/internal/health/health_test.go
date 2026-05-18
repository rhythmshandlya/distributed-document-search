package health

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeChecker struct {
	name     string
	status   string
	critical bool
}

func (f fakeChecker) Name() string                            { return f.name }
func (f fakeChecker) Critical() bool                          { return f.critical }
func (f fakeChecker) Check(_ context.Context) (string, error) {
	if f.status == "up" {
		return "up", nil
	}
	if f.status == "degraded" {
		return "degraded", nil
	}
	return "down", errors.New("simulated failure")
}

func TestReadyz_AllUp_Returns200(t *testing.T) {
	h := NewHandler([]Checker{
		fakeChecker{"opensearch", "up", true},
		fakeChecker{"qdrant", "up", true},
		fakeChecker{"embed", "up", false},
	})
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/readyz", nil), rec)
	require.NoError(t, h.Readyz(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"status":"ready"`)
}

func TestReadyz_NonCriticalDown_Returns200Degraded(t *testing.T) {
	h := NewHandler([]Checker{
		fakeChecker{"opensearch", "up", true},
		fakeChecker{"embed", "down", false},
	})
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/readyz", nil), rec)
	require.NoError(t, h.Readyz(c))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"status":"degraded"`)
}

func TestReadyz_CriticalDown_Returns503(t *testing.T) {
	h := NewHandler([]Checker{
		fakeChecker{"opensearch", "down", true},
	})
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/readyz", nil), rec)
	require.NoError(t, h.Readyz(c))
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Contains(t, rec.Body.String(), `"status":"not-ready"`)
}
