package grpcclients

import (
	"context"
	"time"

	"google.golang.org/grpc"

	embedv1 "github.com/dss/gateway/internal/grpcclients/gen/embed/v1"
)

// EmbedClient is a thin wrapper around the generated Embedder gRPC stub
// that applies per-call deadlines and adapts proto types to plain Go types.
type EmbedClient struct {
	stub embedv1.EmbedderClient
}

// NewEmbedClient builds an EmbedClient from an already-dialed gRPC connection.
func NewEmbedClient(conn *grpc.ClientConn) *EmbedClient {
	return &EmbedClient{stub: embedv1.NewEmbedderClient(conn)}
}

// Embed returns a single dense vector for the given text.
// Timeout: 300 ms tuned for CPU-only BGE-small on a laptop (~30 ms steady,
// up to ~200 ms cold). Production target with GPU embed-svc is 100 ms.
func (c *EmbedClient) Embed(ctx context.Context, text string) ([]float32, error) {
	ctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	resp, err := c.stub.Embed(ctx, &embedv1.EmbedRequest{Text: text})
	if err != nil {
		return nil, err
	}
	return resp.Vector, nil
}

// EmbedBatch returns one dense vector per input text, preserving order.
func (c *EmbedClient) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	resp, err := c.stub.EmbedBatch(ctx, &embedv1.EmbedBatchRequest{Texts: texts})
	if err != nil {
		return nil, err
	}
	out := make([][]float32, len(resp.Vectors))
	for i, v := range resp.Vectors {
		out[i] = v.Values
	}
	return out, nil
}

// Health returns the embed service's reported status string
// ("ok" | "loading" | "error") or "down" with an error on RPC failure.
func (c *EmbedClient) Health(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	resp, err := c.stub.Health(ctx, &embedv1.HealthRequest{})
	if err != nil {
		return "down", err
	}
	return resp.Status, nil
}
