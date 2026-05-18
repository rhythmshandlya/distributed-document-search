package osclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/opensearch-project/opensearch-go/v3"
	"github.com/opensearch-project/opensearch-go/v3/opensearchapi"
)

// Client is the indexer's slim OpenSearch facade: index one chunk by chunk_id,
// or delete every chunk that belongs to a (tenant_id, doc_id) parent document.
// TLS verification is skipped to support local self-signed dev clusters.
type Client struct {
	c     *opensearchapi.Client
	index string
}

func New(url, index string) (*Client, error) {
	c, err := opensearchapi.NewClient(opensearchapi.Config{
		Client: opensearch.Config{
			Addresses: []string{url},
			Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		},
	})
	if err != nil {
		return nil, err
	}
	return &Client{c: c, index: index}, nil
}

// ChunkArgs is the input contract for UpsertChunk; the writer passes a struct
// literal so the public surface stays a single value-typed argument rather than
// a long positional parameter list.
type ChunkArgs struct {
	ChunkID     string
	DocID       string
	TenantID    string
	Title       string
	Body        string
	ChunkOffset int
	Metadata    map[string]any
	IndexedAt   time.Time
}

// chunkDoc is the on-the-wire JSON shape persisted in OpenSearch. Field names
// must match the index mapping defined by the gateway's EnsureIndex.
type chunkDoc struct {
	ChunkID     string         `json:"chunk_id"`
	DocID       string         `json:"doc_id"`
	TenantID    string         `json:"tenant_id"`
	ChunkOffset int            `json:"chunk_offset"`
	Title       string         `json:"title"`
	Body        string         `json:"body"`
	Metadata    map[string]any `json:"metadata,omitempty"`
	IndexedAt   time.Time      `json:"indexed_at"`
}

func (cl *Client) UpsertChunk(ctx context.Context, a ChunkArgs) error {
	if a.IndexedAt.IsZero() {
		a.IndexedAt = time.Now().UTC()
	}
	d := chunkDoc{
		ChunkID: a.ChunkID, DocID: a.DocID, TenantID: a.TenantID, ChunkOffset: a.ChunkOffset,
		Title: a.Title, Body: a.Body, Metadata: a.Metadata, IndexedAt: a.IndexedAt,
	}
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if _, err := cl.c.Index(ctx, opensearchapi.IndexReq{
		Index:      cl.index,
		DocumentID: a.ChunkID,
		Body:       bytes.NewReader(b),
	}); err != nil {
		return fmt.Errorf("os index: %w", err)
	}
	return nil
}

// DeleteParent removes every chunk row whose (tenant_id, doc_id) matches. The
// bool/filter shape (term filters, no must clause) keeps the query unscored
// and lets OpenSearch evaluate it as a cheap keyword lookup.
func (cl *Client) DeleteParent(ctx context.Context, tenantID, docID string) error {
	q := map[string]any{
		"query": map[string]any{
			"bool": map[string]any{
				"filter": []any{
					map[string]any{"term": map[string]any{"doc_id": docID}},
					map[string]any{"term": map[string]any{"tenant_id": tenantID}},
				},
			},
		},
	}
	b, _ := json.Marshal(q)
	if _, err := cl.c.Document.DeleteByQuery(ctx, opensearchapi.DocumentDeleteByQueryReq{
		Indices: []string{cl.index},
		Body:    bytes.NewReader(b),
	}); err != nil {
		return fmt.Errorf("os delete_by_query: %w", err)
	}
	return nil
}
