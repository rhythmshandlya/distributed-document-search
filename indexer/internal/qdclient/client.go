package qdclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client is a hand-rolled Qdrant REST client. We don't depend on Qdrant's Go
// SDK to keep the indexer's dependency surface minimal and to match the shape
// of the gateway's qdrant.Repo (which also uses the REST API).
type Client struct {
	baseURL    string
	collection string
	httpc      *http.Client
}

// New constructs a client for the given Qdrant REST endpoint. Per-request
// deadlines are inherited from ctx, but a hard 5s ceiling guards against a
// hung Qdrant when callers pass a long-lived context.
func New(host string, port int, collection string) *Client {
	return &Client{
		baseURL:    fmt.Sprintf("http://%s:%d", host, port),
		collection: collection,
		httpc:      &http.Client{Timeout: 5 * time.Second},
	}
}

// PointArgs is the input contract for UpsertChunk.
type PointArgs struct {
	ChunkID  string
	DocID    string
	TenantID string
	Vector   []float32
}

// UpsertChunk writes (or replaces) a single point keyed by chunk_id. wait=true
// blocks until the write is durable so the consumer offset commit reflects
// reality rather than an in-flight buffer.
func (c *Client) UpsertChunk(ctx context.Context, p PointArgs) error {
	body := map[string]any{
		"points": []map[string]any{{
			"id":     p.ChunkID,
			"vector": p.Vector,
			"payload": map[string]any{
				"tenant_id": p.TenantID,
				"doc_id":    p.DocID,
			},
		}},
	}
	return c.doJSON(ctx, http.MethodPut, "/collections/"+c.collection+"/points?wait=true", body)
}

// DeleteParent fans a filter-based delete out to every point with the given
// (tenant_id, doc_id) payload, mirroring DocumentDeleteByQuery on the OS side.
func (c *Client) DeleteParent(ctx context.Context, tenantID, docID string) error {
	body := map[string]any{
		"filter": map[string]any{
			"must": []any{
				map[string]any{"key": "tenant_id", "match": map[string]any{"value": tenantID}},
				map[string]any{"key": "doc_id", "match": map[string]any{"value": docID}},
			},
		},
	}
	return c.doJSON(ctx, http.MethodPost, "/collections/"+c.collection+"/points/delete?wait=true", body)
}

func (c *Client) doJSON(ctx context.Context, method, path string, body any) error {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	all, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("qdrant %s %s: status=%d body=%s", method, path, resp.StatusCode, string(all))
	}
	return nil
}
