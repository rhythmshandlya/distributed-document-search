package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	HTTPPort           int
	OpenSearchURL      string
	OpenSearchIndex    string
	QdrantHost         string
	QdrantPort         int
	QdrantCollection   string
	RedisAddr          string
	KafkaBrokers       string
	EmbedServiceAddr   string
	RerankServiceAddr  string
	JWTPublicKeyPath   string
	IndexingLagTimeout time.Duration
	LogLevel           string
	OTLPEndpoint       string
	ServiceName        string
	MetricsEnabled     bool
}

func Load() Config {
	return Config{
		HTTPPort:           atoi("HTTP_PORT", 8080),
		OpenSearchURL:      env("OPENSEARCH_URL", "http://opensearch:9200"),
		OpenSearchIndex:    env("OPENSEARCH_INDEX", "documents"),
		QdrantHost:         env("QDRANT_HOST", "qdrant"),
		QdrantPort:         atoi("QDRANT_PORT", 6334),
		QdrantCollection:   env("QDRANT_COLLECTION", "documents"),
		RedisAddr:          env("REDIS_ADDR", "redis:6379"),
		KafkaBrokers:       env("KAFKA_BROKERS", "kafka:9092"),
		EmbedServiceAddr:   env("EMBED_SERVICE_ADDR", "embed-service:50051"),
		RerankServiceAddr:  env("RERANK_SERVICE_ADDR", "rerank-service:50052"),
		JWTPublicKeyPath:   env("JWT_PUBLIC_KEY_PATH", ""),
		IndexingLagTimeout: time.Duration(atoi("INDEXING_LAG_TIMEOUT_MS", 3000)) * time.Millisecond,
		LogLevel:           env("LOG_LEVEL", "info"),
		OTLPEndpoint:       env("OTEL_EXPORTER_OTLP_ENDPOINT", ""),
		ServiceName:        env("OTEL_SERVICE_NAME", "dss-gateway"),
		MetricsEnabled:     env("METRICS_ENABLED", "true") == "true",
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func atoi(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return def
}
