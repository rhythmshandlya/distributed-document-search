package grpcclients

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	rerankv1 "github.com/dss/gateway/internal/grpcclients/gen/rerank/v1"
)

type fakeRerankServer struct {
	rerankv1.UnimplementedRerankerServer
}

func (s *fakeRerankServer) Rerank(_ context.Context, req *rerankv1.RerankRequest) (*rerankv1.RerankResponse, error) {
	scored := make([]*rerankv1.ScoredCandidate, len(req.Candidates))
	for i, c := range req.Candidates {
		// Score descends with index so order is deterministic.
		scored[i] = &rerankv1.ScoredCandidate{DocId: c.DocId, Score: float32(len(req.Candidates) - i)}
	}
	return &rerankv1.RerankResponse{Scored: scored, ModelVersion: "fake"}, nil
}

func (s *fakeRerankServer) Health(_ context.Context, _ *rerankv1.HealthRequest) (*rerankv1.HealthResponse, error) {
	return &rerankv1.HealthResponse{Status: "ok", ModelVersion: "fake"}, nil
}

func startFakeRerank(t *testing.T) (string, func()) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	s := grpc.NewServer()
	rerankv1.RegisterRerankerServer(s, &fakeRerankServer{})
	go func() { _ = s.Serve(lis) }()
	return lis.Addr().String(), func() { s.Stop() }
}

func TestRerankClient_Rerank_Roundtrip(t *testing.T) {
	addr, cleanup := startFakeRerank(t)
	defer cleanup()

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer conn.Close()

	c := NewRerankClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	scored, err := c.Rerank(ctx, "q", []RerankCandidate{
		{DocID: "a", Text: "alpha"},
		{DocID: "b", Text: "beta"},
		{DocID: "c", Text: "gamma"},
	})
	require.NoError(t, err)
	require.Len(t, scored, 3)
	require.Equal(t, "a", scored[0].DocID)
	require.Equal(t, float32(3), scored[0].Score)
	require.Equal(t, "c", scored[2].DocID)
	require.Equal(t, float32(1), scored[2].Score)
}

func TestRerankClient_HealthOK(t *testing.T) {
	addr, cleanup := startFakeRerank(t)
	defer cleanup()

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer conn.Close()

	c := NewRerankClient(conn)
	status, err := c.Health(context.Background())
	require.NoError(t, err)
	require.Equal(t, "ok", status)
}
