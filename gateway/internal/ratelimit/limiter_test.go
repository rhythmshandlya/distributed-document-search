//go:build integration

package ratelimit

import (
	"context"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func startRedis(t *testing.T) (*redis.Client, func()) {
	ctx := context.Background()
	req := tc.ContainerRequest{
		Image:        "redis:7.2-alpine",
		ExposedPorts: []string{"6379/tcp"},
		WaitingFor:   wait.ForLog("Ready to accept connections").WithStartupTimeout(30 * time.Second),
	}
	c, _ := tc.GenericContainer(ctx, tc.GenericContainerRequest{ContainerRequest: req, Started: true})
	host, _ := c.Host(ctx)
	port, _ := c.MappedPort(ctx, "6379")
	r := redis.NewClient(&redis.Options{Addr: host + ":" + port.Port()})
	return r, func() { _ = c.Terminate(ctx); r.Close() }
}

func TestLimiter_AllowsUntilBurst(t *testing.T) {
	r, cleanup := startRedis(t)
	defer cleanup()
	l := New(r, Config{Burst: 5, RefillPerSec: 2})

	ctx := context.Background()
	allowed := 0
	for i := 0; i < 10; i++ {
		ok, _, err := l.Allow(ctx, "acme")
		require.NoError(t, err)
		if ok {
			allowed++
		}
	}
	require.Equal(t, 5, allowed, "should allow exactly the burst")
}

func TestLimiter_RefillsOverTime(t *testing.T) {
	r, cleanup := startRedis(t)
	defer cleanup()
	l := New(r, Config{Burst: 2, RefillPerSec: 4})
	ctx := context.Background()
	_, _, _ = l.Allow(ctx, "x")
	_, _, _ = l.Allow(ctx, "x")
	ok, _, _ := l.Allow(ctx, "x")
	require.False(t, ok)
	time.Sleep(600 * time.Millisecond)
	ok, _, _ = l.Allow(ctx, "x")
	require.True(t, ok)
}
