package health

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
)

type Checker interface {
	Name() string
	Critical() bool
	Check(ctx context.Context) (status string, err error)
}

type Handler struct {
	checkers []Checker
	timeout  time.Duration
}

func NewHandler(checkers []Checker) *Handler {
	return &Handler{checkers: checkers, timeout: 2 * time.Second}
}

type depReport struct {
	Status    string `json:"status"`
	LatencyMs int64  `json:"latency_ms"`
	Circuit   string `json:"circuit,omitempty"`
}

type readyzResp struct {
	Status       string               `json:"status"`
	Dependencies map[string]depReport `json:"dependencies"`
	CheckedAt    string               `json:"checked_at"`
}

func (h *Handler) Readyz(c echo.Context) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), h.timeout)
	defer cancel()

	deps := make(map[string]depReport, len(h.checkers))
	var (
		mu              sync.Mutex
		wg              sync.WaitGroup
		criticalDown    bool
		nonCriticalDown bool
	)
	for _, ch := range h.checkers {
		wg.Add(1)
		go func(ch Checker) {
			defer wg.Done()
			t0 := time.Now()
			status, err := ch.Check(ctx)
			latency := time.Since(t0).Milliseconds()
			report := depReport{Status: status, LatencyMs: latency}
			if err != nil || status == "down" {
				report.Status = "down"
				if ch.Critical() {
					mu.Lock()
					criticalDown = true
					mu.Unlock()
				} else {
					mu.Lock()
					nonCriticalDown = true
					mu.Unlock()
				}
			} else if status == "degraded" {
				mu.Lock()
				nonCriticalDown = true
				mu.Unlock()
			}
			mu.Lock()
			deps[ch.Name()] = report
			mu.Unlock()
		}(ch)
	}
	wg.Wait()

	resp := readyzResp{
		Dependencies: deps,
		CheckedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	switch {
	case criticalDown:
		resp.Status = "not-ready"
		return c.JSON(http.StatusServiceUnavailable, resp)
	case nonCriticalDown:
		resp.Status = "degraded"
		return c.JSON(http.StatusOK, resp)
	default:
		resp.Status = "ready"
		return c.JSON(http.StatusOK, resp)
	}
}

func (h *Handler) Healthz(c echo.Context) error {
	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}
