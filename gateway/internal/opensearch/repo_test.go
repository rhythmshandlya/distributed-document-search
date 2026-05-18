//go:build integration
package opensearch

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func startOpenSearch(t *testing.T) (string, func()) {
	t.Helper()
	ctx := context.Background()
	req := tc.ContainerRequest{
		Image:        "opensearchproject/opensearch:2.14.0",
		ExposedPorts: []string{"9200/tcp"},
		Env: map[string]string{
			"discovery.type":              "single-node",
			"DISABLE_INSTALL_DEMO_CONFIG": "true",
			"DISABLE_SECURITY_PLUGIN":     "true",
			"OPENSEARCH_JAVA_OPTS":        "-Xms512m -Xmx512m",
		},
		WaitingFor: wait.ForHTTP("/_cluster/health").WithPort("9200/tcp").WithStartupTimeout(120 * time.Second),
	}
	c, err := tc.GenericContainer(ctx, tc.GenericContainerRequest{ContainerRequest: req, Started: true})
	require.NoError(t, err)
	host, _ := c.Host(ctx)
	port, _ := c.MappedPort(ctx, "9200")
	return "http://" + host + ":" + port.Port(), func() { _ = c.Terminate(ctx) }
}

func TestRepo_IndexGetDelete_Roundtrip(t *testing.T) {
	url, cleanup := startOpenSearch(t)
	defer cleanup()

	client, err := NewClient([]string{url})
	require.NoError(t, err)
	repo := NewRepo(client, "documents-test")
	ctx := context.Background()

	require.NoError(t, repo.EnsureIndex(ctx))

	doc := Document{
		DocID:     "test-1",
		TenantID:  "acme",
		ChunkID:   "test-1-0",
		Title:     "Hello World",
		Body:      "Greetings to all programmers.",
		IndexedAt: time.Now().UTC(),
	}
	require.NoError(t, repo.Upsert(ctx, doc))
	require.NoError(t, repo.Refresh(ctx))

	got, err := repo.Get(ctx, "acme", "test-1-0")
	require.NoError(t, err)
	require.Equal(t, "Hello World", got.Title)

	require.NoError(t, repo.Delete(ctx, "acme", "test-1-0"))
}

func TestRepo_Search_TenantFilter(t *testing.T) {
	url, cleanup := startOpenSearch(t)
	defer cleanup()
	client, _ := NewClient([]string{url})
	repo := NewRepo(client, "documents-test")
	ctx := context.Background()
	require.NoError(t, repo.EnsureIndex(ctx))

	for i, tenant := range []string{"acme", "globex"} {
		require.NoError(t, repo.Upsert(ctx, Document{
			DocID:    "d" + string(rune('0'+i)),
			ChunkID:  "d" + string(rune('0'+i)) + "-0",
			TenantID: tenant,
			Title:    "kubernetes networking",
			Body:     "CNI plugins manage pod networks",
		}))
	}
	require.NoError(t, repo.Refresh(ctx))

	hits, err := repo.Search(ctx, "acme", "kubernetes", 10)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, "acme", hits[0].TenantID)
}
