package embedclient

import (
	"context"
	"time"

	"google.golang.org/grpc"

	embedv1 "github.com/dss/indexer/internal/embedclient/gen/embed/v1"
)

// Client is a thin wrapper around the generated Embedder gRPC stub. The 5s
// deadline is generous because indexing latency is not user-facing and the
// first batch after model load can take several seconds on cold start.
type Client struct {
	stub embedv1.EmbedderClient
}

func New(conn *grpc.ClientConn) *Client {
	return &Client{stub: embedv1.NewEmbedderClient(conn)}
}

func (c *Client) Embed(ctx context.Context, text string) ([]float32, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := c.stub.Embed(ctx, &embedv1.EmbedRequest{Text: text})
	if err != nil {
		return nil, err
	}
	return r.Vector, nil
}
