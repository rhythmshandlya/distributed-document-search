package auth

import (
	"context"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
)

type ctxKey int

const claimsKey ctxKey = 1

// ClaimsCtxKey returns the context key used to store claims.
// Exported so tests in other packages can inject claims directly.
func ClaimsCtxKey() any { return claimsKey }

func ClaimsFrom(c echo.Context) *Claims {
	if v := c.Request().Context().Value(claimsKey); v != nil {
		if cl, ok := v.(*Claims); ok {
			return cl
		}
	}
	return nil
}

func Middleware(v *Validator) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			h := c.Request().Header.Get("Authorization")
			const prefix = "Bearer "
			if !strings.HasPrefix(h, prefix) {
				return c.JSON(http.StatusUnauthorized, problemDetail(http.StatusUnauthorized, "missing-bearer", "Authorization Bearer token required"))
			}
			cl, err := v.Validate(strings.TrimPrefix(h, prefix))
			if err != nil {
				return c.JSON(http.StatusUnauthorized, problemDetail(http.StatusUnauthorized, "invalid-token", err.Error()))
			}
			if t := c.QueryParam("tenant"); t != "" && t != cl.TenantID {
				return c.JSON(http.StatusForbidden, problemDetail(http.StatusForbidden, "tenant-mismatch", "JWT tenant_id does not match ?tenant"))
			}
			ctx := context.WithValue(c.Request().Context(), claimsKey, cl)
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
}

func problemDetail(status int, code, detail string) map[string]any {
	return map[string]any{
		"type":   "https://search.example/errors/" + code,
		"title":  code,
		"status": status,
		"detail": detail,
	}
}
