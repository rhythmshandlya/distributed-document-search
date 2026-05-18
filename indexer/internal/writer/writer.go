package writer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/dss/indexer/internal/chunker"
	"github.com/dss/indexer/internal/consumer"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// Embedder converts text into a dense vector. Implementations should apply
// their own per-call deadline; the writer does not impose one.
type Embedder interface {
	Embed(ctx context.Context, text string) ([]float32, error)
}

// OSWriter is the subset of the OpenSearch repo the indexer uses.
type OSWriter interface {
	UpsertChunk(ctx context.Context, c ChunkDoc) error
	DeleteParent(ctx context.Context, tenantID, docID string) error
}

// QDWriter is the subset of the Qdrant repo the indexer uses.
type QDWriter interface {
	UpsertChunk(ctx context.Context, p ChunkPoint) error
	DeleteParent(ctx context.Context, tenantID, docID string) error
}

// ChunkDoc is the OpenSearch-shaped payload one writer call sends per chunk.
type ChunkDoc struct {
	ChunkID     string
	DocID       string
	TenantID    string
	ChunkOffset int
	Title       string
	Body        string
	Metadata    map[string]any
	IndexedAt   time.Time
}

// ChunkPoint is the Qdrant-shaped payload one writer call sends per chunk.
type ChunkPoint struct {
	ChunkID  string
	DocID    string
	TenantID string
	Vector   []float32
}

// Writer is the consumer.Handler that fans a single message out into N chunks,
// embeds each, and dual-writes to OpenSearch + Qdrant. The chunk ID is a
// deterministic UUID-shaped hash of (doc_id, offset) so retries are idempotent
// at the chunk grain.
type Writer struct {
	embed Embedder
	os    OSWriter
	qd    QDWriter
}

func New(e Embedder, os OSWriter, qd QDWriter) *Writer {
	return &Writer{embed: e, os: os, qd: qd}
}

// Handle dispatches by op. delete fans out to both stores; upsert chunks the
// title+body, embeds each chunk, and writes to both stores. Any error returned
// from Handle prevents the Kafka commit so the message is redelivered.
func (w *Writer) Handle(ctx context.Context, msg consumer.Message) error {
	switch msg.Op {
	case "delete":
		if err := w.os.DeleteParent(ctx, msg.TenantID, msg.DocID); err != nil {
			return err
		}
		return w.qd.DeleteParent(ctx, msg.TenantID, msg.DocID)
	case "upsert":
		return w.upsert(ctx, msg)
	default:
		return nil
	}
}

func (w *Writer) upsert(ctx context.Context, msg consumer.Message) error {
	tracer := otel.Tracer("dss-indexer")
	chunks := chunker.Chunk(msg.Title+"\n"+msg.Body, chunker.Config{MaxTokens: 256, Overlap: 64})
	for _, ch := range chunks {
		chunkID := makeChunkID(msg.DocID, ch.Offset)

		embedCtx, embedSpan := tracer.Start(ctx, "indexer.embed",
			trace.WithAttributes(
				attribute.String("doc.id", msg.DocID),
				attribute.Int("chunk.offset", ch.Offset),
			))
		vec, err := w.embed.Embed(embedCtx, ch.Text)
		embedSpan.End()
		if err != nil {
			return err
		}

		writeCtx, writeSpan := tracer.Start(ctx, "indexer.dual_write",
			trace.WithAttributes(
				attribute.String("doc.id", msg.DocID),
				attribute.String("chunk.id", chunkID),
			))
		if err := w.os.UpsertChunk(writeCtx, ChunkDoc{
			ChunkID: chunkID, DocID: msg.DocID, TenantID: msg.TenantID, ChunkOffset: ch.Offset,
			Title: msg.Title, Body: ch.Text, Metadata: msg.Metadata, IndexedAt: time.Now().UTC(),
		}); err != nil {
			writeSpan.End()
			return err
		}
		if err := w.qd.UpsertChunk(writeCtx, ChunkPoint{
			ChunkID: chunkID, DocID: msg.DocID, TenantID: msg.TenantID, Vector: vec,
		}); err != nil {
			writeSpan.End()
			return err
		}
		writeSpan.End()
	}
	return nil
}

// makeChunkID returns a UUID-shaped (8-4-4-4-12) deterministic identifier
// derived from doc_id + offset; this lets retries upsert the same chunk row
// rather than spawn duplicates.
func makeChunkID(docID string, offset int) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s#%d", docID, offset)))
	hx := hex.EncodeToString(h[:16])
	return hx[0:8] + "-" + hx[8:12] + "-" + hx[12:16] + "-" + hx[16:20] + "-" + hx[20:32]
}
