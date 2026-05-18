package chunker

import "strings"

// Config controls chunk sizing. MaxTokens is approximated by whitespace-delimited
// words (cheap, predictable; sufficient for retrieval-quality chunks). Overlap
// must be strictly less than MaxTokens or it is reset to MaxTokens/4 to avoid
// pathological zero/negative strides.
type Config struct {
	MaxTokens int
	Overlap   int
}

// Slice is a single output chunk: Text (whitespace-normalised) and the word
// Offset into the original document where the chunk begins (useful for citation
// reconstruction and downstream provenance).
type Slice struct {
	Text   string
	Offset int
}

// Chunk splits text into overlapping word windows of at most MaxTokens words each.
// Empty input returns nil. Inputs shorter than MaxTokens return a single chunk.
func Chunk(text string, cfg Config) []Slice {
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = 256
	}
	if cfg.Overlap < 0 || cfg.Overlap >= cfg.MaxTokens {
		cfg.Overlap = cfg.MaxTokens / 4
	}

	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	if len(words) <= cfg.MaxTokens {
		return []Slice{{Text: strings.Join(words, " "), Offset: 0}}
	}

	stride := cfg.MaxTokens - cfg.Overlap
	if stride <= 0 {
		stride = cfg.MaxTokens
	}

	var out []Slice
	for start := 0; start < len(words); start += stride {
		end := start + cfg.MaxTokens
		if end > len(words) {
			end = len(words)
		}
		out = append(out, Slice{
			Text:   strings.Join(words[start:end], " "),
			Offset: start,
		})
		if end == len(words) {
			break
		}
	}
	return out
}
