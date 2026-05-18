package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/dss/indexer/internal/consumer"
	"github.com/dss/indexer/internal/embedclient"
	"github.com/dss/indexer/internal/obs"
	"github.com/dss/indexer/internal/osclient"
	"github.com/dss/indexer/internal/qdclient"
	"github.com/dss/indexer/internal/writer"
)

const qdrantRESTPort = 6333

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	osURL := env("OPENSEARCH_URL", "http://opensearch:9200")
	osIndex := env("OPENSEARCH_INDEX", "documents")
	qdHost := env("QDRANT_HOST", "qdrant")
	qdCol := env("QDRANT_COLLECTION", "documents")
	kafkaBroker := env("KAFKA_BROKERS", "kafka:9092")
	embedAddr := env("EMBED_SERVICE_ADDR", "embed-service:50051")
	otlpEndpoint := env("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	serviceName := env("OTEL_SERVICE_NAME", "dss-indexer")

	shutdownTracer, err := obs.InitTracer(context.Background(), serviceName, otlpEndpoint, 0.1)
	if err != nil {
		slog.Error("otel tracer init", "err", err)
	}
	defer shutdownTracer(context.Background())

	obs.MustRegister()
	metricsPort := env("METRICS_PORT", "9100")
	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", promhttp.Handler())
	metricsSrv := &http.Server{Addr: ":" + metricsPort, Handler: metricsMux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		slog.Info("indexer metrics listening", "port", metricsPort)
		if err := metricsSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("metrics listen", "err", err)
		}
	}()
	defer metricsSrv.Close()

	osC, err := osclient.New(osURL, osIndex)
	if err != nil {
		slog.Error("osclient", "err", err)
		os.Exit(1)
	}
	qdC := qdclient.New(qdHost, qdrantRESTPort, qdCol)

	conn, err := grpc.NewClient(embedAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		slog.Error("embed dial", "err", err)
		os.Exit(1)
	}
	embC := embedclient.New(conn)

	w := writer.New(
		&embedAdapter{embC},
		&osAdapter{osC},
		&qdAdapter{qdC},
	)

	ctx, cancel := context.WithCancel(context.Background())
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() { <-stop; cancel() }()

	c := consumer.New(
		[]string{kafkaBroker},
		"doc.upsert",
		"indexer-group-"+strconv.Itoa(os.Getpid()),
		w,
	)
	slog.Info("indexer starting", "topic", "doc.upsert", "broker", kafkaBroker)
	if err := c.Run(ctx); err != nil {
		slog.Error("consumer", "err", err)
		os.Exit(1)
	}
}

// Adapter shims bridge the concrete client types to the small interfaces the
// writer depends on; keeping them in main.go avoids pulling client packages
// into writer's import graph.
type embedAdapter struct{ c *embedclient.Client }

func (a *embedAdapter) Embed(ctx context.Context, text string) ([]float32, error) {
	return a.c.Embed(ctx, text)
}

type osAdapter struct{ c *osclient.Client }

func (a *osAdapter) UpsertChunk(ctx context.Context, d writer.ChunkDoc) error {
	return a.c.UpsertChunk(ctx, osclient.ChunkArgs{
		ChunkID:     d.ChunkID,
		DocID:       d.DocID,
		TenantID:    d.TenantID,
		Title:       d.Title,
		Body:        d.Body,
		ChunkOffset: d.ChunkOffset,
		Metadata:    d.Metadata,
		IndexedAt:   d.IndexedAt,
	})
}
func (a *osAdapter) DeleteParent(ctx context.Context, tenantID, docID string) error {
	return a.c.DeleteParent(ctx, tenantID, docID)
}

type qdAdapter struct{ c *qdclient.Client }

func (a *qdAdapter) UpsertChunk(ctx context.Context, p writer.ChunkPoint) error {
	return a.c.UpsertChunk(ctx, qdclient.PointArgs{
		ChunkID:  p.ChunkID,
		DocID:    p.DocID,
		TenantID: p.TenantID,
		Vector:   p.Vector,
	})
}
func (a *qdAdapter) DeleteParent(ctx context.Context, tenantID, docID string) error {
	return a.c.DeleteParent(ctx, tenantID, docID)
}
