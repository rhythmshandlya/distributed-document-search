package qdrant

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Point struct {
	ID      string
	Vector  []float32
	Payload map[string]any
}

type Hit struct {
	ID      string
	Score   float64
	Payload map[string]any
}

type Repo struct {
	baseURL    string
	collection string
	httpc      *http.Client
}

// NewRepo: host is hostname, restPort is the Qdrant REST API port (typically 6333).
func NewRepo(host string, restPort int, collection string) (*Repo, error) {
	return &Repo{
		baseURL:    fmt.Sprintf("http://%s:%d", host, restPort),
		collection: collection,
		httpc:      &http.Client{Timeout: 5 * time.Second},
	}, nil
}

func (r *Repo) EnsureCollection(ctx context.Context, dim int) error {
	body := map[string]any{
		"vectors":     map[string]any{"size": dim, "distance": "Cosine"},
		"hnsw_config": map[string]any{"m": 16, "ef_construct": 200, "full_scan_threshold": 10000},
	}
	// Tolerate 4xx on collection create (already exists, etc.)
	_ = r.doJSON(ctx, http.MethodPut, "/collections/"+r.collection, body, nil)

	// Payload indexes — tolerate failures (already exists)
	_ = r.doJSON(ctx, http.MethodPut, "/collections/"+r.collection+"/index",
		map[string]any{
			"field_name":   "tenant_id",
			"field_schema": map[string]any{"type": "keyword", "is_tenant": true},
		}, nil)
	_ = r.doJSON(ctx, http.MethodPut, "/collections/"+r.collection+"/index",
		map[string]any{
			"field_name":   "doc_id",
			"field_schema": "keyword",
		}, nil)
	return nil
}

func (r *Repo) Upsert(ctx context.Context, p Point) error {
	body := map[string]any{
		"points": []map[string]any{{
			"id":      p.ID,
			"vector":  p.Vector,
			"payload": p.Payload,
		}},
	}
	return r.doJSON(ctx, http.MethodPut, "/collections/"+r.collection+"/points?wait=true", body, nil)
}

func (r *Repo) Delete(ctx context.Context, id string) error {
	body := map[string]any{"points": []string{id}}
	return r.doJSON(ctx, http.MethodPost, "/collections/"+r.collection+"/points/delete?wait=true", body, nil)
}

func (r *Repo) Search(ctx context.Context, tenantID string, vec []float32, topK int) ([]Hit, error) {
	body := map[string]any{
		"vector":       vec,
		"limit":        topK,
		"with_payload": true,
		"filter": map[string]any{
			"must": []any{
				map[string]any{"key": "tenant_id", "match": map[string]any{"value": tenantID}},
			},
		},
	}
	var out []byte
	if err := r.doJSON(ctx, http.MethodPost, "/collections/"+r.collection+"/points/search", body, &out); err != nil {
		return nil, err
	}
	var sr struct {
		Result []struct {
			ID      any            `json:"id"`
			Score   float64        `json:"score"`
			Payload map[string]any `json:"payload"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &sr); err != nil {
		return nil, err
	}
	hits := make([]Hit, 0, len(sr.Result))
	for _, h := range sr.Result {
		// Defense-in-depth tenant check
		if t, _ := h.Payload["tenant_id"].(string); t != tenantID {
			continue
		}
		hits = append(hits, Hit{ID: fmt.Sprint(h.ID), Score: h.Score, Payload: h.Payload})
	}
	return hits, nil
}

func (r *Repo) doJSON(ctx context.Context, method, path string, body any, out *[]byte) error {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, method, r.baseURL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.httpc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	all, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("qdrant %s %s: status=%d body=%s", method, path, resp.StatusCode, string(all))
	}
	if out != nil {
		*out = all
	}
	return nil
}
