package grpcclients

import (
	"context"
	"time"

	"google.golang.org/grpc"

	rerankv1 "github.com/dss/gateway/internal/grpcclients/gen/rerank/v1"
)

// RerankClient wraps the generated Reranker gRPC stub with per-call deadlines
// and adapts proto types to plain Go types used elsewhere in the gateway.
type RerankClient struct {
	stub rerankv1.RerankerClient
}

// ScoredDoc is a (doc_id, score) pair returned from the reranker.
type ScoredDoc struct {
	DocID string
	Score float32
}

// RerankCandidate is a single (doc_id, text) input pair for reranking.
type RerankCandidate struct {
	DocID string
	Text  string
}

// NewRerankClient builds a RerankClient from an already-dialed gRPC connection.
func NewRerankClient(conn *grpc.ClientConn) *RerankClient {
	return &RerankClient{stub: rerankv1.NewRerankerClient(conn)}
}

// Rerank sends a query plus candidate docs and returns server-side scored docs
// in the order chosen by the reranker.
// Timeout: 1500 ms is tuned for CPU-only MiniLM-L6 on a laptop (~10 cands).
// In a 1000 QPS production deployment with a GPU rerank-svc this drops to 200 ms.
func (c *RerankClient) Rerank(ctx context.Context, query string, cands []RerankCandidate) ([]ScoredDoc, error) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	req := &rerankv1.RerankRequest{Query: query}
	for _, k := range cands {
		req.Candidates = append(req.Candidates, &rerankv1.Candidate{DocId: k.DocID, Text: k.Text})
	}

	resp, err := c.stub.Rerank(ctx, req)
	if err != nil {
		return nil, err
	}

	out := make([]ScoredDoc, len(resp.Scored))
	for i, s := range resp.Scored {
		out[i] = ScoredDoc{DocID: s.DocId, Score: s.Score}
	}
	return out, nil
}

// Health returns the rerank service's reported status string
// ("ok" | "loading" | "error") or "down" with an error on RPC failure.
func (c *RerankClient) Health(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	resp, err := c.stub.Health(ctx, &rerankv1.HealthRequest{})
	if err != nil {
		return "down", err
	}
	return resp.Status, nil
}
