package consumer

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/dss/indexer/internal/obs"
	"github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// Handler processes a single decoded Message. Returning a non-nil error prevents
// the offset from being committed so the message will be redelivered on retry.
type Handler interface {
	Handle(ctx context.Context, msg Message) error
}

// Message is the payload schema produced by the gateway on the doc.* topics.
// Op is "upsert" or "delete"; for delete only DocID and TenantID are required.
type Message struct {
	Op       string         `json:"op"`
	DocID    string         `json:"doc_id"`
	TenantID string         `json:"tenant_id"`
	Title    string         `json:"title,omitempty"`
	Body     string         `json:"body,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// Consumer is an at-least-once Kafka consumer using manual offset commits so a
// crash or panic between handle and commit will cause redelivery rather than loss.
type Consumer struct {
	r *kafka.Reader
	h Handler
}

// New wires a consumer for the given group and topic. CommitInterval=0 disables
// the auto-commit ticker; offsets are committed explicitly only after the
// handler succeeds.
func New(brokers []string, topic, groupID string, h Handler) *Consumer {
	return &Consumer{
		r: kafka.NewReader(kafka.ReaderConfig{
			Brokers:        brokers,
			Topic:          topic,
			GroupID:        groupID,
			MinBytes:       1,
			MaxBytes:       10 * 1024 * 1024,
			CommitInterval: 0,
		}),
		h: h,
	}
}

// Run blocks until ctx is cancelled. It fetches, decodes, dispatches, and
// commits per-message; parse errors are logged and committed (poison-pill skip)
// while handler errors leave the offset uncommitted for retry.
func (c *Consumer) Run(ctx context.Context) error {
	defer c.r.Close()
	for {
		m, err := c.r.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			slog.Error("fetch", "err", err)
			continue
		}
		var msg Message
		if err := json.Unmarshal(m.Value, &msg); err != nil {
			slog.Error("parse", "err", err, "key", string(m.Key))
			_ = c.r.CommitMessages(ctx, m)
			continue
		}
		tenant := msg.TenantID
		if tenant == "" {
			tenant = "unknown"
		}
		if !m.Time.IsZero() {
			lag := time.Since(m.Time).Seconds()
			if lag < 0 {
				lag = 0
			}
			obs.IndexLag.WithLabelValues(tenant).Set(lag)
		}
		tracer := otel.Tracer("dss-indexer")
		msgCtx, span := tracer.Start(ctx, "indexer.process_message",
			trace.WithAttributes(
				attribute.String("doc.id", msg.DocID),
				attribute.String("tenant.id", msg.TenantID),
				attribute.String("op", msg.Op),
			))
		handleErr := c.h.Handle(msgCtx, msg)
		span.End()
		if handleErr != nil {
			obs.MessagesProcessed.WithLabelValues(msg.Op, "error").Inc()
			slog.Error("handle", "err", handleErr, "doc_id", msg.DocID)
			continue
		}
		obs.MessagesProcessed.WithLabelValues(msg.Op, "ok").Inc()
		if err := c.r.CommitMessages(ctx, m); err != nil {
			slog.Error("commit", "err", err)
		}
	}
}
