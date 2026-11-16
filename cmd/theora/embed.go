package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/fileio"
)

var errEmbedderOff = errors.New("embedding is off or unavailable")

const geminiEmbeddingURL = "https://generativelanguage.googleapis.com/v1beta"

type liveEmbedder struct {
	dir, home string
	settings  *config.Retrieval
	read      func() *config.Retrieval
	http      *http.Client
}

func retrievalSettings(r *config.Retrieval) *config.Retrieval {
	if r == nil {
		r = config.Default("", "").Retrieval
	}
	copy := *r
	return &copy
}

func (e liveEmbedder) Snapshot() (engine.Embedder, *config.Retrieval) {
	r := e.settings
	if e.read != nil {
		r = e.read()
	}
	r = retrievalSettings(r)
	c := codex.Embedder{Provider: r.Provider, Model: r.Model, URL: r.URL, HTTP: e.http}
	if r.Provider == "gemini" {
		c.URL = geminiEmbeddingURL
		c.Key = readAPIKey(e.dir, googleAuthFile)
	}
	home := e.home
	if home == "" {
		home = filepath.Dir(e.dir)
	}
	ready := r.Method == "embedding" && (r.Provider == "local" || r.Provider == "gemini" && c.Key != "")
	return &embeddingSnapshot{client: c, ready: ready, cache: filepath.Join(home, "cache", "embeddings")}, r
}

func (e liveEmbedder) Ready() bool {
	frozen, _ := e.Snapshot()
	return frozen.Ready()
}

func (e liveEmbedder) Embed(ctx context.Context, texts []string, query bool) ([][]float32, []codex.RequestUsage, error) {
	frozen, _ := e.Snapshot()
	return frozen.Embed(ctx, texts, query)
}

type embeddingSnapshot struct {
	client    codex.Embedder
	ready     bool
	cache     string
	mu        sync.Mutex
	dimension int
}

func (e *embeddingSnapshot) Ready() bool { return e.ready }

func (e *embeddingSnapshot) Embed(ctx context.Context, texts []string, query bool) ([][]float32, []codex.RequestUsage, error) {
	if !e.ready {
		return nil, nil, errEmbedderOff
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if query {
		vectors, usage, err := e.client.Embed(ctx, texts, true)
		if err == nil && len(vectors) > 0 {
			e.dimension = len(vectors[0])
		}
		return vectors, usage, err
	}
	return e.documents(ctx, texts)
}

func (e *embeddingSnapshot) documents(ctx context.Context, texts []string) ([][]float32, []codex.RequestUsage, error) {
	vectors := make([][]float32, len(texts))
	var missing []string
	var indexes []int
	for i, text := range texts {
		vectors[i] = readEmbedding(e.path(text), e.dimension)
		if vectors[i] == nil {
			missing = append(missing, text)
			indexes = append(indexes, i)
		}
	}
	var usage []codex.RequestUsage
	if len(missing) > 0 {
		fresh, used, err := e.client.Embed(ctx, missing, false)
		usage = used
		if err != nil {
			return nil, usage, err
		}
		for i, index := range indexes {
			vectors[index] = fresh[i]
		}
	}
	if !matchingEmbeddings(vectors, e.dimension) {
		return nil, usage, errors.New("embedding document and query dimensions differ")
	}
	for _, i := range indexes {
		if err := e.save(texts[i], vectors[i]); err != nil {
			return nil, usage, err
		}
	}
	return vectors, usage, nil
}

func (e *embeddingSnapshot) path(text string) string {
	identity, _ := json.Marshal([]string{e.client.Provider, e.client.URL, e.client.Model, text})
	return filepath.Join(e.cache, keyRevision(string(identity))+".f32")
}

func (e *embeddingSnapshot) save(text string, vector []float32) error {
	data := make([]byte, len(vector)*4)
	for i, value := range vector {
		binary.LittleEndian.PutUint32(data[i*4:], math.Float32bits(value))
	}
	if err := os.MkdirAll(e.cache, 0700); err != nil {
		return err
	}
	return fileio.WriteFile(e.path(text), data, 0600)
}

func readEmbedding(path string, dimension int) []float32 {
	data, err := fileio.ReadFile(path)
	if err != nil || len(data) == 0 || len(data)%4 != 0 || len(data) > 8192*4 || dimension > 0 && len(data) != dimension*4 {
		return nil
	}
	vector := make([]float32, len(data)/4)
	for i := range vector {
		value := math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return nil
		}
		vector[i] = value
	}
	return vector
}

func matchingEmbeddings(vectors [][]float32, dimension int) bool {
	if len(vectors) == 0 {
		return true
	}
	if dimension == 0 {
		dimension = len(vectors[0])
	}
	for _, vector := range vectors {
		if len(vector) != dimension {
			return false
		}
	}
	return true
}
