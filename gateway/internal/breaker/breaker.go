// Package breaker wraps sony/gobreaker with a small ctx-aware API
// tailored for the gateway's outbound calls (ML services, search backends).
package breaker

import (
	"context"
	"time"

	"github.com/dss/gateway/internal/obs"
	"github.com/sony/gobreaker"
)

func stateToFloat(s gobreaker.State) float64 {
	switch s {
	case gobreaker.StateClosed:
		return 0
	case gobreaker.StateHalfOpen:
		return 1
	case gobreaker.StateOpen:
		return 2
	default:
		return -1
	}
}

// Config tunes the underlying circuit breaker. Zero values fall back to
// conservative defaults (5 consecutive failures, 30s open duration).
type Config struct {
	// MaxFailures is the number of consecutive failures that trip the breaker.
	MaxFailures uint32
	// OpenDuration is how long the breaker stays open before transitioning
	// to half-open, expressed in milliseconds.
	OpenDuration uint32
}

// Breaker is a thin, ctx-aware wrapper around gobreaker.CircuitBreaker.
type Breaker struct {
	cb *gobreaker.CircuitBreaker
}

// New constructs a Breaker with the given name and config.
func New(name string, cfg Config) *Breaker {
	if cfg.MaxFailures == 0 {
		cfg.MaxFailures = 5
	}
	if cfg.OpenDuration == 0 {
		cfg.OpenDuration = 30_000
	}
	b := &Breaker{
		cb: gobreaker.NewCircuitBreaker(gobreaker.Settings{
			Name: name,
			ReadyToTrip: func(c gobreaker.Counts) bool {
				return c.ConsecutiveFailures >= cfg.MaxFailures
			},
			Timeout: time.Duration(cfg.OpenDuration) * time.Millisecond,
			OnStateChange: func(name string, _, to gobreaker.State) {
				obs.CircuitState.WithLabelValues(name).Set(stateToFloat(to))
			},
		}),
	}
	obs.CircuitState.WithLabelValues(name).Set(stateToFloat(b.cb.State()))
	return b
}

// Do runs fn under the breaker. When the breaker is open, fn is not invoked
// and gobreaker.ErrOpenState is returned.
func (b *Breaker) Do(ctx context.Context, fn func(context.Context) error) error {
	_, err := b.cb.Execute(func() (any, error) {
		return nil, fn(ctx)
	})
	return err
}

// State returns the current breaker state as a lowercase string suitable
// for logs and metrics labels: "closed" | "half-open" | "open" | "unknown".
func (b *Breaker) State() string {
	switch b.cb.State() {
	case gobreaker.StateClosed:
		return "closed"
	case gobreaker.StateHalfOpen:
		return "half-open"
	case gobreaker.StateOpen:
		return "open"
	default:
		return "unknown"
	}
}
