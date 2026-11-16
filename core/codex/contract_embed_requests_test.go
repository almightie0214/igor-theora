package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestEmbedRequests(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"Gemini", checkEmbedGemini},
		{"Local", checkEmbedLocal},
		{"LargeResponse", checkEmbedLargeResponse},
		{"InvalidResponses", checkEmbedInvalidResponses},
		{"BatchFailures", checkEmbedBatchFailures},
		{"CredentialRedirect", checkEmbedCredentialRedirect},
		{"DefaultEndpointAndTimeout", checkEmbedDefaultEndpointAndTimeout},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkEmbedGemini(t *testing.T) {
	for _, tc := range []struct {
		query, missing bool
		count          int
	}{{false, false, 201}, {true, false, 201}, {false, false, 150}, {false, true, 150}} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			var sizes []int
			var mu sync.Mutex
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/models/gemini-embedding-001:batchEmbedContents" || r.Header.Get("x-goog-api-key") != "google-embed-key" || r.Header.Get("Authorization") != "" {
					t.Error("incorrect Gemini request endpoint or headers")
				}
				var body struct {
					Requests []struct {
						Model, TaskType string
						Content         struct{ Parts []struct{ Text string } }
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				sizes = append(sizes, len(body.Requests))
				mu.Unlock()
				embeddings := make([]map[string]any, len(body.Requests))
				for i, request := range body.Requests {
					wantTask := "RETRIEVAL_DOCUMENT"
					if tc.query {
						wantTask = "RETRIEVAL_QUERY"
					}
					if request.Model != "models/gemini-embedding-001" || request.TaskType != wantTask || len(request.Content.Parts) != 1 {
						t.Errorf("incorrect Gemini request entry: %+v", request)
						return
					}
					n, err := strconv.Atoi(request.Content.Parts[0].Text)
					if err != nil {
						t.Error(err)
						return
					}
					embeddings[i] = map[string]any{"values": []float32{float32(n), 1}}
				}
				bodyOut := map[string]any{"embeddings": embeddings}
				if !tc.missing || len(body.Requests) == 100 {
					bodyOut["usageMetadata"] = map[string]int{"promptTokenCount": len(body.Requests) * 3}
				}
				json.NewEncoder(w).Encode(bodyOut)
			}))
			defer server.Close()
			texts := make([]string, tc.count)
			for i := range texts {
				texts[i] = strconv.Itoa(i)
			}
			values, usage, err := (Embedder{Provider: "gemini", Model: "gemini-embedding-001", Key: "google-embed-key", URL: server.URL + "/"}).Embed(context.Background(), texts, tc.query)
			mu.Lock()
			gotSizes := append([]int(nil), sizes...)
			mu.Unlock()
			wantSizes := []int{100, 50}
			if tc.count == 201 {
				wantSizes = []int{100, 100, 1}
			}
			var want []RequestUsage
			for _, size := range wantSizes {
				request := RequestUsage{Model: "gemini-embedding-001"}
				if !tc.missing || size == 100 {
					request.Usage = Usage{Input: size * 3, Known: UsageKnown{Input: true}}
				}
				want = append(want, request)
			}
			if err != nil || !reflect.DeepEqual(gotSizes, wantSizes) || !reflect.DeepEqual(usage, want) || len(values) != len(texts) {
				t.Fatalf("sizes=%v count=%d usage=%+v err=%v", gotSizes, len(values), usage, err)
			}
			for i, value := range values {
				if !reflect.DeepEqual(value, []float32{float32(i), 1}) {
					t.Fatalf("response order changed at %d: %v", i, value)
				}
			}
		})
	}
}

func checkEmbedLocal(t *testing.T) {
	for _, reported := range []bool{false, true} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" || r.URL.Path != "/ollama/api/embed" || r.URL.RawQuery != "keep=value/" || r.Header.Get("x-goog-api-key") != "" || r.Header.Get("Authorization") != "" {
				t.Error("incorrect local endpoint or authentication")
			}
			var body map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			var model string
			var input []string
			if json.Unmarshal(body["model"], &model) != nil || json.Unmarshal(body["input"], &input) != nil || len(body) != 2 || model != "nomic-embed-text" || !reflect.DeepEqual(input, []string{"first", "second"}) {
				t.Errorf("incorrect local request: %s", body)
			}
			response := map[string]any{"embeddings": [][]float32{{1, 2}, {3, 4}}}
			if reported {
				response["prompt_eval_count"] = 17
			}
			_ = json.NewEncoder(w).Encode(response)
		}))
		defer server.Close()
		values, usage, err := (Embedder{Provider: "local", Model: "nomic-embed-text", URL: server.URL + "/ollama/?keep=value/", Key: "must-not-send"}).Embed(context.Background(), []string{"first", "second"}, true)
		input := 0
		if reported {
			input = 17
		}
		if err != nil || !reflect.DeepEqual(values, [][]float32{{1, 2}, {3, 4}}) || !reflect.DeepEqual(usage, []RequestUsage{{Model: "nomic-embed-text", Usage: Usage{Input: input, Known: UsageKnown{Input: reported}}}}) {
			t.Fatalf("values=%v usage=%+v err=%v", values, usage, err)
		}
	}
}

func checkEmbedLargeResponse(t *testing.T) {
	vector := make([]float32, 3072)
	for i := range vector {
		vector[i] = 0.12345678
	}
	embeddings := make([]map[string]any, 100)
	for i := range embeddings {
		embeddings[i] = map[string]any{"values": vector}
	}
	body, err := json.Marshal(map[string]any{"embeddings": embeddings})
	if err != nil {
		t.Fatal(err)
	}
	if len(body) <= 2*1024*1024 {
		t.Fatal("fixture does not exercise a response above the judge size limit")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(body) }))
	defer server.Close()
	values, _, err := (Embedder{Provider: "gemini", Model: "m", URL: server.URL}).Embed(context.Background(), make([]string, 100), false)
	if err != nil || len(values) != 100 {
		t.Fatalf("count=%d err=%v", len(values), err)
	}
	for _, value := range values {
		if !reflect.DeepEqual(value, vector) {
			t.Fatal("large response vector changed")
		}
	}
}

func checkEmbedInvalidResponses(t *testing.T) {
	for _, provider := range []string{"gemini", "local"} {
		for _, tc := range []struct {
			name, vectors, want string
			count               int
		}{
			{"dimension-limit", "[[" + strings.Repeat("1,", 8192) + "1]]", "dimensions out of range", 1},
			{"count", "[]", "count mismatch", 1},
			{"empty", "[[]]", "dimensions out of range", 1},
			{"null-vector", "[null]", "dimensions out of range", 1},
			{"null-value", "[[null]]", "nonfinite value", 1},
			{"different-lengths", "[[1],[1,2]]", "dimensions mismatch", 2},
			{"float-overflow", "[[1e100]]", "invalid JSON", 1},
			{"infinity", "[[Infinity]]", "invalid JSON", 1},
			{"nan", "[[NaN]]", "invalid JSON", 1},
		} {
			t.Run(provider+"/"+tc.name, func(t *testing.T) {
				body := embedResponseBody(provider, tc.vectors)
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
				defer server.Close()
				values, usage, err := (Embedder{Provider: provider, Model: "m", URL: server.URL}).Embed(context.Background(), make([]string, tc.count), false)
				if err == nil || values != nil || !strings.Contains(err.Error(), tc.want) || !reflect.DeepEqual(usage, []RequestUsage{{Model: "m", Failed: true}}) {
					t.Fatalf("values=%v err=%v, want %s", values, err, tc.want)
				}
			})
		}
		checkEmbedErrorBodies(t, provider)
	}
}

func embedResponseBody(provider, vectors string) string {
	if provider == "local" {
		return `{"embeddings":` + vectors + `}`
	}
	// Preserve malformed numeric JSON as well as valid vector test cases.
	inner := strings.TrimSuffix(strings.TrimPrefix(vectors, "["), "]")
	if inner == "" {
		return `{"embeddings":[]}`
	}
	return `{"embeddings":[{"values":` + strings.ReplaceAll(inner, "],[", `]},{"values":[`) + `}]}`
}

func checkEmbedErrorBodies(t *testing.T, provider string) {
	key := "secret-\"embedding-key"
	encoded, _ := json.Marshal(key)
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{"http", key + " " + string(encoded), "HTTP 429", 429},
		{"json", key + " " + string(encoded), "invalid JSON", 200},
		{"size", strings.Repeat(" ", 8192*24+64*1024+1), "response too large", 200},
	} {
		t.Run(provider+"/"+tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			_, _, err := (Embedder{Provider: provider, Model: "m", URL: server.URL, Key: key}).Embed(context.Background(), []string{"text"}, false)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), string(encoded[1:len(encoded)-1])) {
				t.Fatalf("unexpected or unsafe error: %v", err)
			}
		})
	}
}

func checkEmbedBatchFailures(t *testing.T) {
	for _, mismatch := range []bool{false, true} {
		t.Run(fmt.Sprint(mismatch), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					io.WriteString(w, `{"embeddings":[`+strings.Repeat(`{"values":[1]},`, 99)+`{"values":[1]}],"usageMetadata":{"promptTokenCount":19}}`)
					return
				}
				if mismatch {
					io.WriteString(w, `{"embeddings":[{"values":[1,2]}],"usageMetadata":{"promptTokenCount":2}}`)
				} else {
					w.WriteHeader(503)
				}
			}))
			defer server.Close()
			_, usage, err := (Embedder{Provider: "gemini", Model: "m", URL: server.URL}).Embed(context.Background(), make([]string, 101), false)
			wantUsage := 19
			if mismatch {
				wantUsage = 21
			}
			if err == nil || len(usage) != 2 || ReportedInput(usage) != wantUsage || calls.Load() != 2 {
				t.Fatalf("calls=%d usage=%+v err=%v", calls.Load(), usage, err)
			}
			if usage[0].Failed || !usage[0].Usage.Known.Input || !usage[1].Failed || usage[1].Usage.Known.Input != mismatch || usage[0].Usage.Known.Output || usage[1].Usage.Known.Output {
				t.Fatalf("batch outcome or reporting changed: %+v", usage)
			}
		})
	}
}

func checkEmbedCredentialRedirect(t *testing.T) {
	var hits atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer destination.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	_, _, err := (Embedder{Provider: "gemini", Model: "m", URL: server.URL, Key: "google-secret"}).Embed(context.Background(), []string{"text"}, false)
	if err == nil || !strings.Contains(err.Error(), "HTTP 307") || hits.Load() != 0 {
		t.Fatalf("redirect destination requests=%d err=%v", hits.Load(), err)
	}
}

func checkEmbedDefaultEndpointAndTimeout(t *testing.T) {
	client := &http.Client{Transport: quotaTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://generativelanguage.googleapis.com/v1beta/models/gemini-embedding-001:batchEmbedContents" {
			t.Error("incorrect default Gemini endpoint", r.URL)
		}
		deadline, ok := r.Context().Deadline()
		if !ok || time.Until(deadline) > 30*time.Second || time.Until(deadline) < 25*time.Second {
			t.Error("embedding request lacks 30-second timeout")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"embeddings":[{"values":[1]}]}`))}, nil
	})}
	_, _, err := (Embedder{Provider: "gemini", Model: "gemini-embedding-001", HTTP: client}).Embed(context.Background(), []string{"text"}, false)
	if err != nil {
		t.Fatal(err)
	}
}
