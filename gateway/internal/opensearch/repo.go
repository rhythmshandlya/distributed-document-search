package opensearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/opensearch-project/opensearch-go/v3/opensearchapi"
)

// Document is the canonical chunk-level record persisted in OpenSearch. ChunkID is
// the _id used in the index so a single source document with multiple chunks maps
// to multiple rows. TenantID participates in every query as a keyword filter for
// hard isolation.
type Document struct {
	DocID       string         `json:"doc_id"`
	ChunkID     string         `json:"chunk_id"`
	ChunkOffset int            `json:"chunk_offset,omitempty"`
	TenantID    string         `json:"tenant_id"`
	Title       string         `json:"title"`
	Body        string         `json:"body"`
	Metadata    map[string]any `json:"metadata,omitempty"`
	Tags        []string       `json:"tags,omitempty"`
	Author      string         `json:"author,omitempty"`
	PublishedAt *time.Time     `json:"published_at,omitempty"`
	IndexedAt   time.Time      `json:"indexed_at"`
	Version     int64          `json:"version,omitempty"`
}

// Hit is the flattened search result projected from a raw OpenSearch _search hit.
// Source preserves the full _source map so callers can opportunistically read
// metadata/tags/author without a separate Get.
type Hit struct {
	ChunkID    string
	DocID      string
	TenantID   string
	Score      float64
	Title      string
	Body       string
	Highlights map[string][]string
	Source     map[string]any
}

// Repo wraps the opensearchapi client with a tenant-aware, index-bound facade.
// All read paths apply a tenant_id keyword filter; mismatches surface as ErrNotFound
// rather than a distinct error to prevent enumeration via timing/error-shape probes.
type Repo struct {
	c     *opensearchapi.Client
	index string
}

// NewRepo binds a Repo to a specific index. Call EnsureIndex once at startup to
// materialise the index with the mapping below if it does not already exist.
func NewRepo(c *opensearchapi.Client, index string) *Repo {
	return &Repo{c: c, index: index}
}

// indexBody defines the chunk-level mapping. title + body copy to a single search_all
// text field so query-time scoring can target one analyzed field while keeping the
// originals available for highlighting and presentation.
const indexBody = `{
  "settings": {
    "number_of_shards": 3,
    "number_of_replicas": 0,
    "refresh_interval": "1s"
  },
  "mappings": {
    "properties": {
      "tenant_id":    { "type": "keyword" },
      "doc_id":       { "type": "keyword" },
      "chunk_id":     { "type": "keyword" },
      "chunk_offset": { "type": "integer" },
      "title":        { "type": "text", "copy_to": "search_all" },
      "body":         { "type": "text", "copy_to": "search_all" },
      "search_all":   { "type": "text" },
      "tags":         { "type": "keyword" },
      "author":       { "type": "keyword" },
      "published_at": { "type": "date" },
      "indexed_at":   { "type": "date" },
      "version":      { "type": "long" }
    }
  }
}`

// ErrNotFound is returned by Get/Delete when the document is absent OR exists under
// a different tenant. Callers MUST NOT distinguish the two cases.
var ErrNotFound = errors.New("not found")

// EnsureIndex creates the index with the chunk mapping if it does not exist; it is
// a no-op when the index is already present. Safe to call repeatedly at startup.
func (r *Repo) EnsureIndex(ctx context.Context) error {
	resp, err := r.c.Indices.Exists(ctx, opensearchapi.IndicesExistsReq{
		Indices: []string{r.index},
	})
	// v3 surfaces non-2xx (including 404) as an error; the *opensearch.Response
	// is still returned so we can check the status code to distinguish "absent"
	// from real transport errors.
	if err != nil {
		if resp == nil || resp.StatusCode != http.StatusNotFound {
			return fmt.Errorf("indices exists: %w", err)
		}
	} else if resp != nil && resp.StatusCode == http.StatusOK {
		return nil
	}

	if _, err := r.c.Indices.Create(ctx, opensearchapi.IndicesCreateReq{
		Index: r.index,
		Body:  strings.NewReader(indexBody),
	}); err != nil {
		return fmt.Errorf("indices create: %w", err)
	}
	return nil
}

// Upsert writes (or overwrites by chunk_id) a single chunk. IndexedAt defaults to
// now-UTC when zero so callers can omit it for the common case.
func (r *Repo) Upsert(ctx context.Context, d Document) error {
	if d.IndexedAt.IsZero() {
		d.IndexedAt = time.Now().UTC()
	}
	body, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if _, err := r.c.Index(ctx, opensearchapi.IndexReq{
		Index:      r.index,
		DocumentID: d.ChunkID,
		Body:       bytes.NewReader(body),
	}); err != nil {
		return fmt.Errorf("index doc: %w", err)
	}
	return nil
}

// Refresh forces a refresh of the index — required in tests immediately after
// Upsert so subsequent searches see the new docs without waiting for the 1s
// refresh interval.
func (r *Repo) Refresh(ctx context.Context) error {
	if _, err := r.c.Indices.Refresh(ctx, &opensearchapi.IndicesRefreshReq{
		Indices: []string{r.index},
	}); err != nil {
		return fmt.Errorf("indices refresh: %w", err)
	}
	return nil
}

// Get returns the chunk by ID, scoped to the given tenant. A missing doc or a
// tenant mismatch are both reported as ErrNotFound.
func (r *Repo) Get(ctx context.Context, tenantID, chunkID string) (*Document, error) {
	resp, err := r.c.Document.Get(ctx, opensearchapi.DocumentGetReq{
		Index:      r.index,
		DocumentID: chunkID,
	})
	if err != nil {
		if resp != nil && resp.Inspect().Response != nil &&
			resp.Inspect().Response.StatusCode == http.StatusNotFound {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get doc: %w", err)
	}
	if !resp.Found {
		return nil, ErrNotFound
	}
	var doc Document
	if err := json.Unmarshal(resp.Source, &doc); err != nil {
		return nil, fmt.Errorf("decode source: %w", err)
	}
	if doc.TenantID != tenantID {
		// Mask cross-tenant existence as a 404 to prevent enumeration.
		return nil, ErrNotFound
	}
	return &doc, nil
}

// Delete removes the chunk if (and only if) it exists under the given tenant.
// Idempotent: deleting a missing or cross-tenant doc returns nil.
func (r *Repo) Delete(ctx context.Context, tenantID, chunkID string) error {
	if _, err := r.Get(ctx, tenantID, chunkID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	if _, err := r.c.Document.Delete(ctx, opensearchapi.DocumentDeleteReq{
		Index:      r.index,
		DocumentID: chunkID,
	}); err != nil {
		return fmt.Errorf("delete doc: %w", err)
	}
	return nil
}

// Search runs a bool query (filter on tenant_id, must on search_all match) and
// returns the top-K hits with highlights. We defensively re-filter on tenant_id
// in Go to guarantee isolation even if the index-time mapping ever drifts.
//
// Implementation note: v3's typed SearchResp omits the per-hit `highlight` block,
// so we re-parse the buffered raw response body (opensearch.Client.Do replaces it
// with a NopCloser over the bytes after the typed decode, so it's safely re-readable)
// to recover highlights alongside the typed hits.
func (r *Repo) Search(ctx context.Context, tenantID, query string, topK int) ([]Hit, error) {
	q := map[string]any{
		"size": topK,
		"query": map[string]any{
			"bool": map[string]any{
				"filter": []any{
					map[string]any{"term": map[string]any{"tenant_id": tenantID}},
				},
				"must": []any{
					map[string]any{"match": map[string]any{"search_all": query}},
				},
			},
		},
		"highlight": map[string]any{
			"fields": map[string]any{
				"title": map[string]any{"fragment_size": 150, "number_of_fragments": 2},
				"body":  map[string]any{"fragment_size": 150, "number_of_fragments": 2},
			},
		},
		"_source": []string{"doc_id", "chunk_id", "tenant_id", "title", "body", "metadata", "tags", "author"},
	}
	body, _ := json.Marshal(q)
	resp, err := r.c.Search(ctx, &opensearchapi.SearchReq{
		Indices: []string{r.index},
		Body:    bytes.NewReader(body),
	})
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}

	// Pull highlights from the raw response body. Index by _id so we can join
	// onto the typed hits.
	highlightsByID := map[string]map[string][]string{}
	if rawResp := resp.Inspect().Response; rawResp != nil && rawResp.Body != nil {
		raw, readErr := io.ReadAll(rawResp.Body)
		if readErr == nil && len(raw) > 0 {
			var parsed struct {
				Hits struct {
					Hits []struct {
						ID        string              `json:"_id"`
						Highlight map[string][]string `json:"highlight"`
					} `json:"hits"`
				} `json:"hits"`
			}
			if json.Unmarshal(raw, &parsed) == nil {
				for _, h := range parsed.Hits.Hits {
					if len(h.Highlight) > 0 {
						highlightsByID[h.ID] = h.Highlight
					}
				}
			}
		}
	}

	hits := make([]Hit, 0, len(resp.Hits.Hits))
	for _, h := range resp.Hits.Hits {
		var src map[string]any
		if len(h.Source) > 0 {
			_ = json.Unmarshal(h.Source, &src)
		}
		hit := Hit{
			Score:      float64(h.Score),
			Source:     src,
			Highlights: highlightsByID[h.ID],
		}
		if v, ok := src["doc_id"].(string); ok {
			hit.DocID = v
		}
		if v, ok := src["chunk_id"].(string); ok {
			hit.ChunkID = v
		}
		if v, ok := src["tenant_id"].(string); ok {
			hit.TenantID = v
		}
		if v, ok := src["title"].(string); ok {
			hit.Title = v
		}
		if v, ok := src["body"].(string); ok {
			hit.Body = v
		}
		if hit.TenantID != tenantID {
			continue
		}
		hits = append(hits, hit)
	}
	return hits, nil
}
