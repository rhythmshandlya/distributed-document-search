package main

import (
	"log/slog"
	"net/http"
	"os"
	"strconv"

	"github.com/dss/gateway/internal/config"
	"github.com/dss/gateway/internal/health"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	e := echo.New()
	e.HideBanner = true
	e.Use(middleware.Recover())
	e.Use(middleware.RequestID())
	healthHandler := health.NewHandler(nil) // dependencies wired in later phases
	e.GET("/api/v1/healthz", healthHandler.Healthz)
	e.GET("/api/v1/readyz", healthHandler.Readyz)

	slog.Info("gateway starting", "port", cfg.HTTPPort)
	if err := e.Start(":" + strconv.Itoa(cfg.HTTPPort)); err != nil && err != http.ErrServerClosed {
		slog.Error("server failed", "err", err)
		os.Exit(1)
	}
}
