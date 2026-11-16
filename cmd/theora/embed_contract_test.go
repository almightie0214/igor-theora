package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/fileio"
)

type embeddingRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embeddingServer struct {
	mu       sync.Mutex
	requests []embeddingRequest
	server   *httptest.Server
}

func newEmbeddingServer(t *testing.T) *embeddingServer {
	t.Helper()
	s := &embeddingServer{}
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req embeddingRequest
		if r.URL.Path != "/api/embed" || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("unexpected embedding request", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		s.mu.Lock()
		s.requests = append(s.requests, req)
		s.mu.Unlock()
		vectors := make([][]float32, len(req.Input))
		for i := range vectors {
			vectors[i] = []float32{1, 2, 3}
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"embeddings": vectors, "prompt_eval_count": 7}); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(s.server.Close)
	return s
}

func (s *embeddingServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

func setEmbedding(t *testing.T, reader *settingsReader, endpoint, model string) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"retrieval": config.Retrieval{Method: "embedding", Provider: "local", URL: endpoint, Model: model}})
	designOK(t, err)
	putSettings(t, reader, string(data))
	_, _, err = reader.reload(contractContext(t))
	designOK(t, err)
}

func searchEmbeddings(t *testing.T, e engine.Embedder) {
	t.Helper()
	for _, query := range []bool{true, false} {
		texts := []string{"document"}
		if query {
			texts = []string{"task state"}
		}
		vectors, usage, err := e.Embed(contractContext(t), texts, query)
		if err != nil || !reflect.DeepEqual(vectors, [][]float32{{1, 2, 3}}) || query && codex.ReportedInput(usage) != 7 {
			t.Fatalf("embedding query=%v vectors=%v usage=%+v err=%v", query, vectors, usage, err)
		}
	}
}

func caseEmbeddingCache(t *testing.T) {
	testHome(t)
	reader, _ := settingsFile(t)
	one, two := newEmbeddingServer(t), newEmbeddingServer(t)
	setEmbedding(t, reader, one.server.URL, "same-model")
	live := liveEmbedder{dir: settingsDir(), read: reader.retrievalSettings}
	for i := 0; i < 2; i++ {
		frozen, _ := live.Snapshot()
		searchEmbeddings(t, frozen)
	}
	if one.count() != 3 {
		t.Fatal("documents were not reused or query was cached", one.count())
	}
	cached, _ := live.Snapshot()
	_, usage, err := cached.Embed(contractContext(t), []string{"document"}, false)
	if err != nil || len(usage) != 0 || one.count() != 3 {
		t.Fatal("cached document invented a request", usage, err, one.count())
	}
	home, err := config.HomeDir()
	designOK(t, err)
	files, err := filepath.Glob(filepath.Join(home, "cache", "embeddings", "*.f32"))
	designOK(t, err)
	if len(files) != 1 {
		t.Fatal("missing document cache", files)
	}
	data, err := fileio.ReadFile(files[0])
	designOK(t, err)
	if len(data) != 12 || math.Float32frombits(binary.LittleEndian.Uint32(data[4:])) != 2 {
		t.Fatal("not little-endian float32", data)
	}
	for _, data := range [][]byte{{1, 2, 3}, make([]byte, 8)} {
		designOK(t, fileio.WriteFile(files[0], data, 0600))
		before := one.count()
		frozen, _ := live.Snapshot()
		searchEmbeddings(t, frozen)
		if one.count() != before+2 {
			t.Fatal("invalid cached vector was reused")
		}
		repaired, err := fileio.ReadFile(files[0])
		designOK(t, err)
		if len(repaired) != 12 {
			t.Fatal("cache was not repaired", repaired)
		}
	}
	setEmbedding(t, reader, two.server.URL, "same-model")
	frozen, _ := live.Snapshot()
	searchEmbeddings(t, frozen)
	if two.count() != 2 {
		t.Fatal("endpoint was omitted from cache identity", two.count())
	}
	setEmbedding(t, reader, two.server.URL, "other-model")
	frozen, _ = live.Snapshot()
	searchEmbeddings(t, frozen)
	if two.count() != 4 {
		t.Fatal("model was omitted from cache identity", two.count())
	}
}

func caseEmbeddingSnapshot(t *testing.T) {
	testHome(t)
	reader, _ := settingsFile(t)
	arrived, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	one := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req embeddingRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if reflect.DeepEqual(req.Input, []string{"task state"}) {
			close(arrived)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		if req.Model != "first" {
			t.Error("snapshot model changed", req.Model)
		}
		_, _ = w.Write([]byte(`{"embeddings":[[1,2,3]],"prompt_eval_count":7}`))
	}))
	defer one.Close()
	defer releaseOnce.Do(func() { close(release) })
	two := newEmbeddingServer(t)
	setEmbedding(t, reader, one.URL, "first")
	live := liveEmbedder{dir: settingsDir(), read: reader.retrievalSettings}
	frozen, settings := live.Snapshot()
	// The returned settings are not the snapshot's mutable source.
	settings.URL = two.server.URL
	done := make(chan error, 1)
	go func() {
		_, _, err := frozen.Embed(contractContext(t), []string{"task state"}, true)
		if err == nil {
			_, _, err = frozen.Embed(contractContext(t), []string{"document"}, false)
		}
		done <- err
	}()
	awaitSignal(t, arrived)
	setEmbedding(t, reader, two.server.URL, "second")
	releaseOnce.Do(func() { close(release) })
	designOK(t, awaitSignal(t, done))
	if two.count() != 0 {
		t.Fatal("old search switched endpoint")
	}
	next, settings := live.Snapshot()
	if settings.Model != "second" {
		t.Fatal("new search did not reread settings", settings)
	}
	searchEmbeddings(t, next)
	if two.count() != 2 {
		t.Fatal("new endpoint request missing")
	}
}

func caseEmbeddingGoogleKey(t *testing.T) {
	testHome(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("x-goog-api-key") != "embedding-secret" || r.URL.Path != "/v1beta/models/gemini-embedding-001:batchEmbedContents" {
			t.Error("Google credential or endpoint missing")
		}
		_, _ = w.Write([]byte(`{"embeddings":[{"values":[1,2,3]}],"usageMetadata":{"promptTokenCount":7}}`))
	}))
	defer server.Close()
	endpoint, err := url.Parse(server.URL)
	designOK(t, err)
	client := &http.Client{Transport: judgeTestTransport(func(r *http.Request) (*http.Response, error) {
		copy := r.Clone(r.Context())
		copy.URL.Scheme, copy.URL.Host = endpoint.Scheme, endpoint.Host
		return http.DefaultTransport.RoundTrip(copy)
	})}
	live := liveEmbedder{dir: settingsDir(), settings: &config.Retrieval{Method: "embedding", Provider: "gemini", Model: "gemini-embedding-001"}, http: client}
	_, _, err = live.Embed(context.Background(), []string{"query"}, true)
	if live.Ready() || !errors.Is(err, errEmbedderOff) || calls.Load() != 0 {
		t.Fatal("missing key sent a request", calls.Load(), err)
	}
	writeTestFile(t, filepath.Join(settingsDir(), googleAuthFile), `{"api_key":"embedding-secret"}`)
	// The judge toggle has no authority over embedding availability.
	writeTestFile(t, filepath.Join(settingsDir(), "judge.json"), `{"enabled":false}`)
	frozen, _ := live.Snapshot()
	searchEmbeddings(t, frozen)
	if calls.Load() != 2 {
		t.Fatal("Google embedding did not use key file", calls.Load())
	}
	designOK(t, os.Remove(filepath.Join(settingsDir(), googleAuthFile)))
	if live.Ready() {
		t.Fatal("deleted key stayed ready")
	}
	_, _, err = frozen.Embed(contractContext(t), []string{"another query"}, true)
	designOK(t, err)
	if calls.Load() != 3 {
		t.Fatal("snapshot did not retain its credential", calls.Load())
	}
}
