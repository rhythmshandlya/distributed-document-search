package obs

import (
	"strconv"
	"time"

	"github.com/labstack/echo/v4"
)

// Middleware emits RED metrics (Rate/Errors/Duration) per request.
// Mode is read from the "mode" query param when present (falls back to "n/a").
func Middleware() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			start := time.Now()
			err := next(c)
			endpoint := c.Path() // route pattern, not the resolved URL
			mode := c.QueryParam("mode")
			if mode == "" {
				mode = "n/a"
			}
			status := strconv.Itoa(c.Response().Status)
			SearchRequests.WithLabelValues(endpoint, mode, status).Inc()
			SearchLatency.WithLabelValues(endpoint, mode, "total").Observe(time.Since(start).Seconds())
			return err
		}
	}
}
