//go:build integration

package cache

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func startRedis(t *testing.T) (string, func()) {
	ctx := context.Background()
	req := tc.ContainerRequest{
		Image:        "redis:7.2-alpine",
		ExposedPorts: []string{"6379/tcp"},
		WaitingFor:   wait.ForLog("Ready to accept connections").WithStartupTimeout(30 * time.Second),
	}
	c, err := tc.GenericContainer(ctx, tc.GenericContainerRequest{ContainerRequest: req, Started: true})
	require.NoError(t, err)
	host, _ := c.Host(ctx)
	port, _ := c.MappedPort(ctx, "6379")
	return host + ":" + port.Port(), func() { _ = c.Terminate(ctx) }
}

func TestCache_SetGet_Roundtrip(t *testing.T) {
	addr, cleanup := startRedis(t)
	defer cleanup()
	c := New(addr)
	ctx := context.Background()

	require.NoError(t, c.SetJSON(ctx, "k1", map[string]string{"x": "y"}, 30*time.Second))
	var out map[string]string
	hit, err := c.GetJSON(ctx, "k1", &out)
	require.NoError(t, err)
	require.True(t, hit)
	require.Equal(t, "y", out["x"])

	hit, err = c.GetJSON(ctx, "no-such-key", &out)
	require.NoError(t, err)
	require.False(t, hit)
}

func TestCache_SingleFlight_DeduplicatesConcurrent(t *testing.T) {
	addr, cleanup := startRedis(t)
	defer cleanup()
	c := New(addr)

	var calls int64
	loader := func() (any, error) {
		atomic.AddInt64(&calls, 1)
		time.Sleep(50 * time.Millisecond)
		return "value", nil
	}
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _ = c.SingleFlight("k", loader)
		}()
	}
	wg.Wait()
	require.Equal(t, int64(1), atomic.LoadInt64(&calls))
}

func TestCache_EmbeddingRoundtrip(t *testing.T) {
	addr, cleanup := startRedis(t)
	defer cleanup()
	c := New(addr)
	ctx := context.Background()
	vec := []float32{0.1, 0.2, 0.3, 0.4}
	require.NoError(t, c.SetEmbedding(ctx, "qhash", vec, 60*time.Second))
	got, hit, err := c.GetEmbedding(ctx, "qhash")
	require.NoError(t, err)
	require.True(t, hit)
	require.InDeltaSlice(t, []float64{0.1, 0.2, 0.3, 0.4}, toF64(got), 1e-6)
}

func toF64(in []float32) []float64 {
	out := make([]float64, len(in))
	for i, v := range in {
		out[i] = float64(v)
	}
	return out
}
