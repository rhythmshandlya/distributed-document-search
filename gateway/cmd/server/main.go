package main

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/dss/gateway/internal/auth"
	"github.com/dss/gateway/internal/breaker"
	"github.com/dss/gateway/internal/cache"
	"github.com/dss/gateway/internal/config"
	"github.com/dss/gateway/internal/grpcclients"
	"github.com/dss/gateway/internal/handlers"
	"github.com/dss/gateway/internal/health"
	gwkafka "github.com/dss/gateway/internal/kafka"
	"github.com/dss/gateway/internal/obs"
	"github.com/dss/gateway/internal/opensearch"
	"github.com/dss/gateway/internal/qdrant"
	"github.com/dss/gateway/internal/ratelimit"
	"github.com/dss/gateway/internal/retriever"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	shutdownTracer, err := obs.InitTracer(context.Background(), cfg.ServiceName, cfg.OTLPEndpoint, 0.1)
	if err != nil {
		slog.Error("otel tracer init", "err", err)
	}
	defer shutdownTracer(context.Background())
	if cfg.MetricsEnabled {
		obs.MustRegister()
	}

	var jwtValidator *auth.Validator
	if cfg.JWTPublicKeyPath != "" {
		b, err := os.ReadFile(cfg.JWTPublicKeyPath)
		if err != nil {
			slog.Error("jwt key read", "err", err)
			os.Exit(1)
		}
		block, _ := pem.Decode(b)
		if block == nil {
			slog.Error("jwt key not PEM")
			os.Exit(1)
		}
		pub, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			slog.Error("jwt key parse", "err", err)
			os.Exit(1)
		}
		rsaKey, ok := pub.(*rsa.PublicKey)
		if !ok {
			slog.Error("jwt key not RSA")
			os.Exit(1)
		}
		jwtValidator = auth.NewValidator(rsaKey)
	}

	// Infrastructure clients
	osRepo, err := opensearch.NewRepoWithURL(cfg.OpenSearchURL, cfg.OpenSearchIndex)
	if err != nil {
		slog.Error("opensearch", "err", err)
		os.Exit(1)
	}
	_ = osRepo.EnsureIndex(context.Background())

	// Qdrant REST API on port 6333 (cfg.QdrantPort defaults to 6334 which is the gRPC port).
	qdRepo, err := qdrant.NewRepo(cfg.QdrantHost, 6333, cfg.QdrantCollection)
	if err != nil {
		slog.Error("qdrant", "err", err)
		os.Exit(1)
	}
	_ = qdRepo.EnsureCollection(context.Background(), 384)

	cacheC := cache.New(cfg.RedisAddr)
	limiter := ratelimit.New(cacheC.RedisClient(), ratelimit.Config{Burst: 100, RefillPerSec: 50})

	embedConn, err := grpc.NewClient(cfg.EmbedServiceAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		slog.Error("embed dial", "err", err)
		os.Exit(1)
	}
	rerankConn, err := grpc.NewClient(cfg.RerankServiceAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		slog.Error("rerank dial", "err", err)
		os.Exit(1)
	}
	embedClient := grpcclients.NewEmbedClient(embedConn)
	rerankClient := grpcclients.NewRerankClient(rerankConn)

	embedBreaker := breaker.New("embed", breaker.Config{MaxFailures: 5, OpenDuration: 30_000})
	rerankBreaker := breaker.New("rerank", breaker.Config{MaxFailures: 5, OpenDuration: 30_000})

	producer := gwkafka.NewProducer([]string{cfg.KafkaBrokers}, "doc.upsert")
	defer producer.Close()

	r := retriever.New(retriever.Deps{
		Sparse:   &sparseAdapter{osRepo},
		Dense:    &denseAdapter{qdRepo},
		Embed:    &embedBreakerAdapter{c: embedClient, b: embedBreaker},
		Rerank:   &rerankAdapter{c: rerankClient, b: rerankBreaker},
		Hydrator: &osHydrator{osRepo},
	})

	e := echo.New()
	e.HideBanner = true
	e.Use(middleware.Recover())
	e.Use(middleware.RequestID())
	e.Use(obs.Middleware())

	e.GET("/metrics", echo.WrapHandler(promhttp.Handler()))

	v1 := e.Group("/api/v1")
	healthH := health.NewHandler(nil) // dependency checks wired later
	v1.GET("/healthz", healthH.Healthz)
	v1.GET("/readyz", healthH.Readyz)

	if jwtValidator != nil {
		authedMW := []echo.MiddlewareFunc{auth.Middleware(jwtValidator), rateLimitMW(limiter)}
		authed := v1.Group("", authedMW...)
		docsH := handlers.NewDocumentsHandler(handlers.DocumentsDeps{
			Producer: producer, OSRepo: &osRepoAdapter{osRepo}, Cache: &tombstoneAdapter{cacheC},
		})
		searchH := handlers.NewSearchHandler(handlers.SearchDeps{Retriever: r, Cache: cacheC})
		authed.POST("/documents", docsH.Post)
		authed.GET("/documents/:id", docsH.Get)
		authed.DELETE("/documents/:id", docsH.Delete)
		authed.GET("/search", searchH.Search)
	} else {
		slog.Warn("JWT_PUBLIC_KEY_PATH not set; documents/search endpoints disabled")
	}

	srv := &http.Server{Addr: ":" + strconv.Itoa(cfg.HTTPPort), Handler: e}
	go func() {
		slog.Info("gateway listening", "port", cfg.HTTPPort)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("listen", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

// === Adapters wiring concrete repos/clients into the retriever's interface contracts ===

type sparseAdapter struct{ r *opensearch.Repo }

func (a *sparseAdapter) Search(ctx context.Context, tenantID, query string, k int) ([]retriever.Candidate, error) {
	hits, err := a.r.Search(ctx, tenantID, query, k)
	if err != nil {
		return nil, err
	}
	out := make([]retriever.Candidate, len(hits))
	for i, h := range hits {
		// ID is chunk_id (the OS _id) so the hydrator's Get(chunkID) resolves.
		// Parent doc_id surfaces later via the hydrated Doc.ID.
		out[i] = retriever.Candidate{ID: h.ChunkID, Rank: i + 1, Score: h.Score, Source: "sparse"}
	}
	return out, nil
}

type denseAdapter struct{ r *qdrant.Repo }

func (a *denseAdapter) Search(ctx context.Context, tenantID string, vec []float32, k int) ([]retriever.Candidate, error) {
	hits, err := a.r.Search(ctx, tenantID, vec, k)
	if err != nil {
		return nil, err
	}
	out := make([]retriever.Candidate, len(hits))
	for i, h := range hits {
		// h.ID is the Qdrant point id, which we set to chunk_id at indexing time.
		out[i] = retriever.Candidate{ID: h.ID, Rank: i + 1, Score: h.Score, Source: "dense"}
	}
	return out, nil
}

type osHydrator struct{ r *opensearch.Repo }

func (h *osHydrator) Hydrate(ctx context.Context, tenantID string, ids []string) (map[string]retriever.Doc, error) {
	out := make(map[string]retriever.Doc, len(ids))
	for _, id := range ids {
		d, err := h.r.Get(ctx, tenantID, id)
		if err != nil {
			continue
		}
		out[id] = retriever.Doc{ID: d.DocID, Title: d.Title, Text: d.Body}
	}
	return out, nil
}

// embedBreakerAdapter wraps EmbedClient with a circuit breaker.
type embedBreakerAdapter struct {
	c *grpcclients.EmbedClient
	b *breaker.Breaker
}

func (a *embedBreakerAdapter) Embed(ctx context.Context, text string) ([]float32, error) {
	var vec []float32
	err := a.b.Do(ctx, func(ctx context.Context) error {
		v, err := a.c.Embed(ctx, text)
		if err != nil {
			return err
		}
		vec = v
		return nil
	})
	return vec, err
}

// rerankAdapter bridges grpcclients.RerankClient (which uses its own Candidate/ScoredDoc
// types) into the retriever.Reranker interface (which uses retriever.RerankCandidate/ScoredDoc),
// wrapping the call in a circuit breaker.
type rerankAdapter struct {
	c *grpcclients.RerankClient
	b *breaker.Breaker
}

func (a *rerankAdapter) Rerank(ctx context.Context, query string, cands []retriever.RerankCandidate) ([]retriever.ScoredDoc, error) {
	in := make([]grpcclients.RerankCandidate, len(cands))
	for i, c := range cands {
		in[i] = grpcclients.RerankCandidate{DocID: c.DocID, Text: c.Text}
	}
	var scored []grpcclients.ScoredDoc
	err := a.b.Do(ctx, func(ctx context.Context) error {
		s, err := a.c.Rerank(ctx, query, in)
		if err != nil {
			return err
		}
		scored = s
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]retriever.ScoredDoc, len(scored))
	for i, s := range scored {
		out[i] = retriever.ScoredDoc{DocID: s.DocID, Score: s.Score}
	}
	return out, nil
}

type osRepoAdapter struct{ r *opensearch.Repo }

func (a *osRepoAdapter) Get(ctx context.Context, tenantID, docID string) (map[string]any, error) {
	d, err := a.r.Get(ctx, tenantID, docID)
	if err != nil {
		return nil, handlers.ErrDocNotFound
	}
	return map[string]any{
		"doc_id": d.DocID, "tenant_id": d.TenantID, "title": d.Title, "body": d.Body, "metadata": d.Metadata,
	}, nil
}

type tombstoneAdapter struct{ c *cache.Cache }

func (a *tombstoneAdapter) SetTombstone(ctx context.Context, tenantID, docID string, ttl time.Duration) error {
	return a.c.SetJSON(ctx, "deleted:"+tenantID+":"+docID, true, ttl)
}

func rateLimitMW(l *ratelimit.Limiter) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			claims := auth.ClaimsFrom(c)
			if claims == nil {
				return next(c)
			}
			ok, remaining, err := l.Allow(c.Request().Context(), claims.TenantID)
			if err != nil {
				return next(c) // fail-open on rate-limit infra failure
			}
			c.Response().Header().Set("X-RateLimit-Remaining", strconv.Itoa(int(remaining)))
			if !ok {
				c.Response().Header().Set("Retry-After", "1")
				return c.JSON(http.StatusTooManyRequests, map[string]any{
					"type": "https://search.example/errors/rate-limited", "title": "rate-limited", "status": 429,
				})
			}
			return next(c)
		}
	}
}
