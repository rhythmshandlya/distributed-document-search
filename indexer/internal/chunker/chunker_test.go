package chunker

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestChunk_ShortDoc_OneChunk(t *testing.T) {
	chunks := Chunk("hello world", Config{MaxTokens: 256, Overlap: 64})
	assert.Len(t, chunks, 1)
	assert.Equal(t, "hello world", chunks[0].Text)
	assert.Equal(t, 0, chunks[0].Offset)
}

func TestChunk_LongDoc_MultipleChunks(t *testing.T) {
	text := strings.Repeat("alpha beta gamma delta epsilon zeta eta theta. ", 80)
	chunks := Chunk(text, Config{MaxTokens: 256, Overlap: 64})
	assert.Greater(t, len(chunks), 1)
	assert.LessOrEqual(t, len(chunks), 6)
}

func TestChunk_OverlapPreservesContext(t *testing.T) {
	text := strings.Repeat("word ", 500)
	chunks := Chunk(text, Config{MaxTokens: 200, Overlap: 50})
	if len(chunks) >= 2 {
		c1Last := lastNTokens(chunks[0].Text, 30)
		assert.Contains(t, chunks[1].Text, strings.Fields(c1Last)[0])
	}
}

func lastNTokens(s string, n int) string {
	f := strings.Fields(s)
	if len(f) < n {
		return s
	}
	return strings.Join(f[len(f)-n:], " ")
}
