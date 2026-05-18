package retriever

import "sort"

// Candidate is a single ranked hit from a retriever (sparse or dense).
type Candidate struct {
	ID         string
	Rank       int     // 1-based rank in its source list
	Score      float64 // original retriever score (BM25 or cosine)
	FusedScore float64 // after RRF
	Source     string  // "sparse" | "dense"
}

// RRF fuses ranked lists using reciprocal rank fusion.
// k=60 is the standard constant (Cormack, Clarke & Buttcher, SIGIR 2009).
func RRF(lists [][]Candidate, k int) []Candidate {
	if k < 0 {
		k = 0
	}
	scores := make(map[string]*Candidate)
	for _, list := range lists {
		for _, c := range list {
			score := 1.0 / float64(k+c.Rank)
			if existing, ok := scores[c.ID]; ok {
				existing.FusedScore += score
			} else {
				cp := c
				cp.FusedScore = score
				scores[c.ID] = &cp
			}
		}
	}
	out := make([]Candidate, 0, len(scores))
	for _, c := range scores {
		out = append(out, *c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].FusedScore > out[j].FusedScore
	})
	return out
}
