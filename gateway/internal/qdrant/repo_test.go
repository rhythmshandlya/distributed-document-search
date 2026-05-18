//go:build integration
package qdrant

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func startQdrant(t *testing.T) (string, int, func()) {
	t.Helper()
	ctx := context.Background()
	req := tc.ContainerRequest{
		Image:        "qdrant/qdrant:v1.16.0",
		ExposedPorts: []string{"6333/tcp", "6334/tcp"},
		WaitingFor:   wait.ForHTTP("/readyz").WithPort("6333/tcp").WithStartupTimeout(60 * time.Second),
	}
	c, err := tc.GenericContainer(ctx, tc.GenericContainerRequest{ContainerRequest: req, Started: true})
	require.NoError(t, err)
	host, _ := c.Host(ctx)
	port, _ := c.MappedPort(ctx, "6333")
	return host, int(port.Num()), func() { _ = c.Terminate(ctx) }
}

func makeVec(n int) []float32 {
	v := make([]float32, n)
	v[0] = 1.0
	return v
}

func TestRepo_UpsertSearch_TenantFilter(t *testing.T) {
	host, port, cleanup := startQdrant(t)
	defer cleanup()

	r, err := NewRepo(host, port, "test-docs")
	require.NoError(t, err)
	ctx := context.Background()
	require.NoError(t, r.EnsureCollection(ctx, 384))

	require.NoError(t, r.Upsert(ctx, Point{
		ID:      "11111111-1111-1111-1111-111111111111",
		Vector:  makeVec(384),
		Payload: map[string]any{"tenant_id": "acme", "doc_id": "d1"},
	}))
	require.NoError(t, r.Upsert(ctx, Point{
		ID:      "22222222-2222-2222-2222-222222222222",
		Vector:  makeVec(384),
		Payload: map[string]any{"tenant_id": "globex", "doc_id": "d2"},
	}))

	hits, err := r.Search(ctx, "acme", makeVec(384), 10)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, "acme", hits[0].Payload["tenant_id"])
}
