package retriever

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRRF_SingleList_PreservesOrder(t *testing.T) {
	a := []Candidate{{ID: "x", Rank: 1}, {ID: "y", Rank: 2}, {ID: "z", Rank: 3}}
	out := RRF([][]Candidate{a}, 60)
	assert.Equal(t, []string{"x", "y", "z"}, ids(out))
}

func TestRRF_TwoLists_FusesByReciprocalRank(t *testing.T) {
	bm25 := []Candidate{{ID: "a", Rank: 1}, {ID: "b", Rank: 2}, {ID: "c", Rank: 3}}
	dense := []Candidate{{ID: "b", Rank: 1}, {ID: "d", Rank: 2}, {ID: "a", Rank: 3}}
	out := RRF([][]Candidate{bm25, dense}, 60)
	// b is rank 2 in bm25 and rank 1 in dense -> highest combined RRF score
	assert.Equal(t, "b", out[0].ID)
	// a is rank 1 in bm25 and rank 3 in dense -> second
	assert.Equal(t, "a", out[1].ID)
}

func TestRRF_RespectsKConstant(t *testing.T) {
	a := []Candidate{{ID: "x", Rank: 1}}
	b := []Candidate{{ID: "y", Rank: 1}}
	out := RRF([][]Candidate{a, b}, 0)
	assert.Len(t, out, 2)
	assert.InDelta(t, 1.0, out[0].FusedScore, 1e-6)
	assert.InDelta(t, 1.0, out[1].FusedScore, 1e-6)
}

func ids(cs []Candidate) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.ID
	}
	return out
}
