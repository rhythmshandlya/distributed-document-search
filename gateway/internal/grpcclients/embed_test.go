package grpcclients

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	embedv1 "github.com/dss/gateway/internal/grpcclients/gen/embed/v1"
)

type fakeEmbedServer struct {
	embedv1.UnimplementedEmbedderServer
}

func (s *fakeEmbedServer) Embed(_ context.Context, req *embedv1.EmbedRequest) (*embedv1.EmbedResponse, error) {
	vec := make([]float32, 384)
	vec[0] = float32(len(req.Text))
	return &embedv1.EmbedResponse{Vector: vec, ModelVersion: "fake"}, nil
}

func (s *fakeEmbedServer) EmbedBatch(_ context.Context, req *embedv1.EmbedBatchRequest) (*embedv1.EmbedBatchResponse, error) {
	out := make([]*embedv1.Vector, len(req.Texts))
	for i, t := range req.Texts {
		vals := make([]float32, 384)
		vals[0] = float32(len(t))
		out[i] = &embedv1.Vector{Values: vals}
	}
	return &embedv1.EmbedBatchResponse{Vectors: out, ModelVersion: "fake"}, nil
}

func (s *fakeEmbedServer) Health(_ context.Context, _ *embedv1.HealthRequest) (*embedv1.HealthResponse, error) {
	return &embedv1.HealthResponse{Status: "ok", ModelVersion: "fake"}, nil
}

func startFakeEmbed(t *testing.T) (string, func()) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	s := grpc.NewServer()
	embedv1.RegisterEmbedderServer(s, &fakeEmbedServer{})
	go func() { _ = s.Serve(lis) }()
	return lis.Addr().String(), func() { s.Stop() }
}

func TestEmbedClient_Embed_Roundtrip(t *testing.T) {
	addr, cleanup := startFakeEmbed(t)
	defer cleanup()

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer conn.Close()

	c := NewEmbedClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	vec, err := c.Embed(ctx, "hello")
	require.NoError(t, err)
	require.Len(t, vec, 384)
	require.Equal(t, float32(5), vec[0])
}

func TestEmbedClient_EmbedBatch_Roundtrip(t *testing.T) {
	addr, cleanup := startFakeEmbed(t)
	defer cleanup()

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer conn.Close()

	c := NewEmbedClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	vecs, err := c.EmbedBatch(ctx, []string{"ab", "cdef"})
	require.NoError(t, err)
	require.Len(t, vecs, 2)
	require.Equal(t, float32(2), vecs[0][0])
	require.Equal(t, float32(4), vecs[1][0])
}

func TestEmbedClient_HealthOK(t *testing.T) {
	addr, cleanup := startFakeEmbed(t)
	defer cleanup()

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer conn.Close()

	c := NewEmbedClient(conn)
	status, err := c.Health(context.Background())
	require.NoError(t, err)
	require.Equal(t, "ok", status)
}
