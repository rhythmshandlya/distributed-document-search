package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMiddleware_NoToken_401(t *testing.T) {
	k := mintRS256Key(t)
	e := echo.New()
	e.Use(Middleware(NewValidator(&k.PublicKey)))
	e.GET("/x", func(c echo.Context) error { return c.NoContent(http.StatusOK) })
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestMiddleware_ValidToken_PassesClaims(t *testing.T) {
	k := mintRS256Key(t)
	tok := mintToken(t, k, jwt.MapClaims{
		"sub":       "u",
		"tenant_id": "acme",
		"exp":       time.Now().Add(time.Hour).Unix(),
	})
	e := echo.New()
	e.Use(Middleware(NewValidator(&k.PublicKey)))
	e.GET("/x", func(c echo.Context) error {
		cl := ClaimsFrom(c)
		require.NotNil(t, cl)
		return c.String(http.StatusOK, cl.TenantID)
	})
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "acme", rec.Body.String())
}

func TestMiddleware_TenantMismatch_403(t *testing.T) {
	k := mintRS256Key(t)
	tok := mintToken(t, k, jwt.MapClaims{
		"sub":       "u",
		"tenant_id": "acme",
		"exp":       time.Now().Add(time.Hour).Unix(),
	})
	e := echo.New()
	e.Use(Middleware(NewValidator(&k.PublicKey)))
	e.GET("/x", func(c echo.Context) error { return c.NoContent(http.StatusOK) })
	req := httptest.NewRequest(http.MethodGet, "/x?tenant=globex", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusForbidden, rec.Code)
}
