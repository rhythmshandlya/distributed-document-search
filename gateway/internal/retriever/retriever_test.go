package retriever

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeSparse struct {
	hits []Candidate
	err  error
}

func (f *fakeSparse) Search(_ context.Context, _, _ string, _ int) ([]Candidate, error) {
	return f.hits, f.err
}

type fakeDense struct {
	hits []Candidate
	err  error
}

func (f *fakeDense) Search(_ context.Context, _ string, _ []float32, _ int) ([]Candidate, error) {
	return f.hits, f.err
}

type fakeEmbed struct {
	vec []float32
	err error
}

func (f *fakeEmbed) Embed(_ context.Context, _ string) ([]float32, error) {
	return f.vec, f.err
}

type fakeRerank struct {
	scored []ScoredDoc
	err    error
}

func (f *fakeRerank) Rerank(_ context.Context, _ string, _ []RerankCandidate) ([]ScoredDoc, error) {
	return f.scored, f.err
}

type fakeHydrator struct {
	docs map[string]Doc
}

func (f *fakeHydrator) Hydrate(_ context.Context, _ string, ids []string) (map[string]Doc, error) {
	return f.docs, nil
}

func TestRetrieve_HybridHappyPath(t *testing.T) {
	r := New(Deps{
		Sparse: &fakeSparse{hits: []Candidate{
			{ID: "a", Rank: 1, Source: "sparse"}, {ID: "b", Rank: 2, Source: "sparse"},
		}},
		Dense: &fakeDense{hits: []Candidate{
			{ID: "b", Rank: 1, Source: "dense"}, {ID: "c", Rank: 2, Source: "dense"},
		}},
		Embed: &fakeEmbed{vec: make([]float32, 384)},
		Rerank: &fakeRerank{scored: []ScoredDoc{
			{DocID: "b", Score: 0.9}, {DocID: "a", Score: 0.5}, {DocID: "c", Score: 0.3},
		}},
		Hydrator: &fakeHydrator{docs: map[string]Doc{
			"a": {ID: "a", Text: "text a"}, "b": {ID: "b", Text: "text b"}, "c": {ID: "c", Text: "text c"},
		}},
	})
	res, err := r.Retrieve(context.Background(), Request{
		TenantID: "acme", Query: "test", TopK: 3, Mode: "hybrid",
	})
	require.NoError(t, err)
	require.Len(t, res.Results, 3)
	assert.Equal(t, "b", res.Results[0].DocID, "reranker put b first")
}

func TestRetrieve_EmbedDown_FallsBackToBM25(t *testing.T) {
	r := New(Deps{
		Sparse:   &fakeSparse{hits: []Candidate{{ID: "a", Rank: 1, Source: "sparse"}}},
		Dense:    &fakeDense{hits: nil},
		Embed:    &fakeEmbed{err: errors.New("embed down")},
		Rerank:   &fakeRerank{scored: []ScoredDoc{{DocID: "a", Score: 0.5}}},
		Hydrator: &fakeHydrator{docs: map[string]Doc{"a": {ID: "a", Text: "t"}}},
	})
	res, err := r.Retrieve(context.Background(), Request{
		TenantID: "acme", Query: "test", TopK: 5, Mode: "hybrid",
	})
	require.NoError(t, err)
	assert.Contains(t, res.Degraded, "no-semantic")
	assert.NotEmpty(t, res.Results)
}

func TestRetrieve_RerankDown_FallsBackToRRF(t *testing.T) {
	r := New(Deps{
		Sparse:   &fakeSparse{hits: []Candidate{{ID: "a", Rank: 1, Source: "sparse"}}},
		Dense:    &fakeDense{hits: []Candidate{{ID: "a", Rank: 1, Source: "dense"}}},
		Embed:    &fakeEmbed{vec: make([]float32, 384)},
		Rerank:   &fakeRerank{err: errors.New("rerank down")},
		Hydrator: &fakeHydrator{docs: map[string]Doc{"a": {ID: "a", Text: "t"}}},
	})
	res, err := r.Retrieve(context.Background(), Request{
		TenantID: "acme", Query: "test", TopK: 5, Mode: "hybrid",
	})
	require.NoError(t, err)
	assert.Contains(t, res.Degraded, "no-rerank")
}
