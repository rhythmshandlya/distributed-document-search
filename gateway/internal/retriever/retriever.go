package retriever

import (
	"context"
	"sort"
	"sync"

	"golang.org/x/sync/errgroup"
)

type SparseRetriever interface {
	Search(ctx context.Context, tenantID, query string, topK int) ([]Candidate, error)
}
type DenseRetriever interface {
	Search(ctx context.Context, tenantID string, vec []float32, topK int) ([]Candidate, error)
}
type Embedder interface {
	Embed(ctx context.Context, text string) ([]float32, error)
}
type Reranker interface {
	Rerank(ctx context.Context, query string, cands []RerankCandidate) ([]ScoredDoc, error)
}
type Hydrator interface {
	Hydrate(ctx context.Context, tenantID string, ids []string) (map[string]Doc, error)
}

type RerankCandidate struct {
	DocID string
	Text  string
}

type ScoredDoc struct {
	DocID string
	Score float32
}

type Doc struct {
	ID         string
	Title      string
	Text       string
	Highlights map[string][]string
	Metadata   map[string]any
	BM25Score  float64
	DenseScore float64
}

type Deps struct {
	Sparse   SparseRetriever
	Dense    DenseRetriever
	Embed    Embedder
	Rerank   Reranker
	Hydrator Hydrator
}

type Retriever struct{ d Deps }

func New(d Deps) *Retriever { return &Retriever{d: d} }

type Request struct {
	TenantID string
	Query    string
	TopK     int
	Mode     string // "hybrid" | "sparse" | "dense" | "rerank_off"
}

type Result struct {
	DocID       string
	Score       float64
	BM25Score   float64
	DenseScore  float64
	RRFScore    float64
	RerankScore float64
	Title       string
	Snippet     string
	Highlights  map[string][]string
	Metadata    map[string]any
}

type Response struct {
	Results  []Result
	Degraded []string
	Took     map[string]int64 // ms per stage
}

const (
	candidatePool = 100
	// rerankCohort capped at 10 (down from 50) so a single CPU-only rerank-svc
	// replica stays inside the per-call timeout on laptop hardware.
	// At cluster scale this should be raised back to 50 with horizontal rerank scaling.
	rerankCohort = 10
)

func (r *Retriever) Retrieve(ctx context.Context, req Request) (Response, error) {
	resp := Response{Took: map[string]int64{}}
	var degMu sync.Mutex
	deg := func(t string) {
		degMu.Lock()
		defer degMu.Unlock()
		for _, d := range resp.Degraded {
			if d == t {
				return
			}
		}
		resp.Degraded = append(resp.Degraded, t)
	}

	var (
		sparseHits, denseHits []Candidate
		mu                    sync.Mutex
	)
	g, gctx := errgroup.WithContext(ctx)

	// Sparse branch (also runs in 'sparse' and 'rerank_off' modes — but the rerank step is gated separately)
	if req.Mode == "hybrid" || req.Mode == "sparse" || req.Mode == "rerank_off" {
		g.Go(func() error {
			hits, err := r.d.Sparse.Search(gctx, req.TenantID, req.Query, candidatePool)
			if err != nil {
				deg("no-lexical")
				return nil
			}
			mu.Lock()
			sparseHits = hits
			mu.Unlock()
			return nil
		})
	}

	// Dense branch (embed + ANN)
	if req.Mode == "hybrid" || req.Mode == "dense" {
		g.Go(func() error {
			vec, err := r.d.Embed.Embed(gctx, req.Query)
			if err != nil {
				deg("no-semantic")
				return nil
			}
			hits, err := r.d.Dense.Search(gctx, req.TenantID, vec, candidatePool)
			if err != nil {
				deg("no-semantic")
				return nil
			}
			mu.Lock()
			denseHits = hits
			mu.Unlock()
			return nil
		})
	}

	_ = g.Wait() // we tolerate individual branch failures via deg()

	// Fuse
	var fused []Candidate
	switch {
	case len(sparseHits) > 0 && len(denseHits) > 0:
		fused = RRF([][]Candidate{sparseHits, denseHits}, 60)
	case len(sparseHits) > 0:
		fused = sparseHits
	case len(denseHits) > 0:
		fused = denseHits
	default:
		return resp, nil
	}

	if len(fused) > rerankCohort {
		fused = fused[:rerankCohort]
	}

	// Hydrate docs (need text for reranker + final response)
	ids := make([]string, len(fused))
	for i, c := range fused {
		ids[i] = c.ID
	}
	docs, _ := r.d.Hydrator.Hydrate(ctx, req.TenantID, ids)

	// Rerank (if mode allows AND rerank service available)
	var rerankScores map[string]float32
	wantsRerank := req.Mode == "hybrid" || req.Mode == "dense" || req.Mode == "sparse"
	if wantsRerank {
		cands := make([]RerankCandidate, 0, len(fused))
		for _, c := range fused {
			d, ok := docs[c.ID]
			if !ok {
				continue
			}
			cands = append(cands, RerankCandidate{DocID: c.ID, Text: d.Text})
		}
		if scored, err := r.d.Rerank.Rerank(ctx, req.Query, cands); err == nil {
			rerankScores = make(map[string]float32, len(scored))
			for _, s := range scored {
				rerankScores[s.DocID] = s.Score
			}
		} else {
			deg("no-rerank")
		}
	}

	// Build final results
	out := make([]Result, 0, len(fused))
	for _, c := range fused {
		d, ok := docs[c.ID]
		if !ok {
			continue
		}
		// Use the hydrated parent doc_id, not the candidate's chunk_id ID.
		parentID := d.ID
		if parentID == "" {
			parentID = c.ID
		}
		res := Result{
			DocID:      parentID,
			BM25Score:  d.BM25Score,
			DenseScore: d.DenseScore,
			RRFScore:   c.FusedScore,
			Title:      d.Title,
			Snippet:    d.Text,
			Highlights: d.Highlights,
			Metadata:   d.Metadata,
		}
		if s, ok := rerankScores[c.ID]; ok {
			res.RerankScore = float64(s)
			res.Score = float64(s)
		} else {
			res.Score = c.FusedScore
		}
		out = append(out, res)
	}
	if rerankScores != nil {
		sort.SliceStable(out, func(i, j int) bool { return out[i].RerankScore > out[j].RerankScore })
	}
	// Dedup: multiple chunks may map to the same parent doc — keep the best-scoring chunk per parent.
	seen := make(map[string]bool, len(out))
	deduped := make([]Result, 0, len(out))
	for _, r := range out {
		if seen[r.DocID] {
			continue
		}
		seen[r.DocID] = true
		deduped = append(deduped, r)
	}
	out = deduped
	if len(out) > req.TopK {
		out = out[:req.TopK]
	}
	resp.Results = out
	return resp, nil
}
