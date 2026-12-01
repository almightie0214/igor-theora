package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

type selectionEmbedder struct {
	vectors            map[string][]float32
	queries, documents [][]string
	err                error
}

func (s *selectionEmbedder) Snapshot() (Embedder, *config.Retrieval) {
	return s, &config.Retrieval{Method: "embedding", Provider: "local", Model: "selection-test", URL: "http://embedding.test"}
}

func (s *selectionEmbedder) Ready() bool { return true }

func (s *selectionEmbedder) Embed(_ context.Context, texts []string, query bool) ([][]float32, []codex.RequestUsage, error) {
	usage := []codex.RequestUsage{{Model: "selection-test", Usage: codex.Usage{Input: 99, Known: codex.UsageKnown{Input: true}}, Failed: s.err != nil}}
	if query {
		s.queries = append(s.queries, append([]string(nil), texts...))
		return [][]float32{{1, 0}}, usage, s.err
	}
	s.documents = append(s.documents, append([]string(nil), texts...))
	vectors := make([][]float32, len(texts))
	for i, text := range texts {
		vectors[i] = s.vectors[text]
	}
	return vectors, usage, s.err
}
