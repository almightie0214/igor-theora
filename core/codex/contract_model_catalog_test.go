package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestModelCatalog(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"CatalogCapabilities", checkCatalogCapabilities},
		{"ListedModelCapabilities", checkListedModelCapabilities},
		{"CoralModelCapabilities", checkCoralModelCapabilities},
		{"CatalogCapabilitiesFailure", checkCatalogCapabilitiesFailure},
		{"WindowMeasurement", checkWindowMeasurement},
		{"WindowMeasurementFailures", checkWindowMeasurementFailures},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkCatalogCapabilities(t *testing.T) {
	body := `{"models":[
		{"slug":"old","max_context_window":872000,"supported_reasoning_levels":[{"effort":"high"},{"effort":"low"},{"effort":"medium"},{"effort":"xhigh"}]},
		{"slug":"new","max_context_window":1050000,"supported_reasoning_levels":[{"effort":"ultra"},{"effort":"max"},{"effort":"high"},{"effort":"high"},{"effort":"invented"}],"service_tiers":[{"id":"priority","name":"Fast","description":"Increased usage"},{"id":"priority","name":"Duplicate"},{"id":""}]},
		{"slug":"empty","supported_reasoning_levels":[],"service_tiers":[]},
		{"slug":"unknown-max-ultra-fast","max_context_window":123},
		{"slug":"null","supported_reasoning_levels":null,"service_tiers":null},
		{"slug":"bad-metadata","max_context_window":456,"supported_reasoning_levels":"private-token","service_tiers":{}},
		{"slug":"old","max_context_window":0,"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"}]}
	]}`
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("missing bearer")
		}
		w.Write([]byte(body))
	}))
	defer server.Close()
	client := NewClient(quotaAuth(t, "codex"), Options{CatalogURL: server.URL})
	models, err := client.CatalogModels(context.Background())
	if err != nil || requests != 1 {
		t.Fatal(models, requests, err)
	}
	if !reflect.DeepEqual(models["old"].ReasoningEfforts, []string{"low", "medium", "high", "xhigh"}) || models["old"].ContextTokens != 872000 {
		t.Fatal(models["old"])
	}
	if !reflect.DeepEqual(models["new"], CatalogModel{1050000, ModelCapabilities{[]string{"high", "max"}, []ServiceTier{{ID: "priority", Name: "Fast", Description: "Increased usage"}}}}) {
		t.Fatal(models["new"])
	}
	if !reflect.DeepEqual(models["empty"].ModelCapabilities, ModelCapabilities{[]string{}, []ServiceTier{}}) {
		t.Fatal("empty lists became unknown", models["empty"])
	}
	for _, id := range []string{"unknown-max-ultra-fast", "null", "bad-metadata"} {
		if !reflect.DeepEqual(models[id].ModelCapabilities, ModelCapabilities{}) {
			t.Fatal("unconfirmed support exposed", id, models[id])
		}
	}
	windows, err := client.Catalog(context.Background())
	if err != nil || requests != 2 || !reflect.DeepEqual(windows, map[string]int{"old": 872000, "new": 1050000, "unknown-max-ultra-fast": 123, "bad-metadata": 456}) {
		t.Fatal("context results changed", windows, requests, err)
	}
	for id, wantJSON := range map[string]string{"empty": `{"reasoning_efforts":[],"service_tiers":[]}`, "null": `{"reasoning_efforts":null,"service_tiers":null}`} {
		data, err := json.Marshal(models[id].ModelCapabilities)
		if err != nil || string(data) != wantJSON {
			t.Fatal(string(data), err)
		}
	}
}

func checkListedModelCapabilities(t *testing.T) {
	const body = `{"data":[{"id":"known","context_length":99,"max_input_tokens":123,"supported_reasoning_levels":[{"effort":"max"},{"effort":"low"}],"service_tiers":[{"id":"actual-tier","name":"Fast"}]},{"id":"unknown-max-ultra-fast","context_length":456},{"id":"empty","supported_reasoning_levels":[],"service_tiers":[]},{"id":"claude-all","capabilities":{"effort":{"supported":true,"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true},"xhigh":{"supported":true},"max":{"supported":true},"ultra":{"supported":true}}}},{"id":"claude-part","capabilities":{"effort":{"supported":true,"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true},"xhigh":{"supported":false},"max":{"supported":false}}}},{"id":"claude-missing","capabilities":{}},{"id":"claude-disabled","capabilities":{"effort":{"supported":false}}},{"id":"claude-bad","capabilities":{"effort":{"supported":true,"high":{"supported":"true"}}}},{"id":"claude-null","capabilities":{"effort":null}},{"id":"xai","capabilities":{"reasoning_effort":["xhigh","high","medium","low","ultra","high"]}},{"id":"xai-none","capabilities":{"reasoning_effort":["none","low","medium","high","xhigh"]}},{"id":"xai-missing","capabilities":{}},{"id":"xai-empty","capabilities":{"reasoning_effort":[]}},{"id":"xai-bad","capabilities":{"reasoning_effort":["high",12]}},{"id":"xai-null","capabilities":{"reasoning_effort":["high",null]}},{"id":"old-first","supported_reasoning_levels":[],"capabilities":{"reasoning_effort":["high"]}},{"id":"old-bad","supported_reasoning_levels":{},"capabilities":{"reasoning_effort":["high"]}}]}`
	var want map[string]CatalogModel
	if err := json.Unmarshal([]byte(`{"known":{"ContextTokens":123,"reasoning_efforts":["low","max"],"service_tiers":[{"id":"actual-tier","name":"Fast","description":""}]},"unknown-max-ultra-fast":{"ContextTokens":456,"reasoning_efforts":null,"service_tiers":null},"empty":{"ContextTokens":0,"reasoning_efforts":[],"service_tiers":[]},"claude-all":{"ContextTokens":0,"reasoning_efforts":["low","medium","high","xhigh","max"],"service_tiers":null},"claude-part":{"ContextTokens":0,"reasoning_efforts":["low","medium","high"],"service_tiers":null},"claude-missing":{"ContextTokens":0,"reasoning_efforts":null,"service_tiers":null},"claude-disabled":{"ContextTokens":0,"reasoning_efforts":[],"service_tiers":null},"claude-bad":{"ContextTokens":0,"reasoning_efforts":null,"service_tiers":null},"claude-null":{"ContextTokens":0,"reasoning_efforts":null,"service_tiers":null},"xai":{"ContextTokens":0,"reasoning_efforts":["low","medium","high","xhigh"],"service_tiers":null},"xai-none":{"ContextTokens":0,"reasoning_efforts":["none","low","medium","high","xhigh"],"service_tiers":null},"xai-missing":{"ContextTokens":0,"reasoning_efforts":null,"service_tiers":null},"xai-empty":{"ContextTokens":0,"reasoning_efforts":[],"service_tiers":null},"xai-bad":{"ContextTokens":0,"reasoning_efforts":null,"service_tiers":null},"xai-null":{"ContextTokens":0,"reasoning_efforts":null,"service_tiers":null},"old-first":{"ContextTokens":0,"reasoning_efforts":[],"service_tiers":null},"old-bad":{"ContextTokens":0,"reasoning_efforts":null,"service_tiers":null}}`), &want); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	defer server.Close()
	for _, provider := range []string{"claude", "xai"} {
		t.Run(provider, func(t *testing.T) {
			client := NewClient(quotaAuth(t, provider), Options{ModelsURL: server.URL})
			models, err := client.ListedModels(context.Background())
			if err != nil || !reflect.DeepEqual(models, want) {
				t.Fatalf("got %#v, %v; want %#v", models, err, want)
			}
			wantWindows := map[string]int{}
			for id, model := range want {
				wantWindows[id] = model.ContextTokens
			}
			windows, err := client.ModelWindows(context.Background())
			if err != nil || !reflect.DeepEqual(windows, wantWindows) {
				t.Fatal(windows, err)
			}
		})
	}
}

func checkCoralModelCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		efforts      []string
	}{
		{"supported", `"reasoning":{"supported_efforts":["low","high","max"],"disable":{"reasoning_effort":"none"}}`, []string{"none", "low", "high", "max"}},
		{"without disable", `"reasoning":{"supported_efforts":["high"],"disable":null}`, []string{"high"}},
		{"missing", `"object":"model"`, nil},
		{"missing array", `"reasoning":{"disable":{}}`, nil},
		{"bad array", `"reasoning":{"supported_efforts":["high",42]}`, nil},
		{"null entry", `"reasoning":{"supported_efforts":[null]}`, nil},
		{"empty array", `"reasoning":{"supported_efforts":[]}`, []string{}},
		{"levels first", `"supported_reasoning_levels":[],"reasoning":{"supported_efforts":["high"]}`, []string{}},
		{"caps first", `"capabilities":{},"reasoning":{"supported_efforts":["high"]}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer "+coralAuth().APIKey {
					t.Error("incorrect model query")
				}
				w.Write([]byte(`{"data":[{"id":"deepseek","context_length":1048576,` + tc.fields + `}]}`))
			}))
			defer server.Close()
			opts := CoralOptions()
			opts.ModelsURL = server.URL + "/v1/models"
			models, err := NewClient(coralAuth(), opts).ListedModels(context.Background())
			got := models["deepseek"]
			if err != nil || got.ContextTokens != 1048576 || !reflect.DeepEqual(got.ReasoningEfforts, tc.efforts) {
				t.Fatalf("model=%+v err=%v", got, err)
			}
		})
	}
}

const windowChunk = "data: {\"object\":\"chat.completion.chunk\",\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"

// measureServer answers like Hive: a chunk stream below the window and the
// numberless overflow 400 above it.
func measureServer(t *testing.T, limit int, requests *int) *httptest.Server {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requests++
		var body struct {
			MaxTokens int `json:"max_tokens"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid measurement body")
		}
		if body.MaxTokens > limit {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"message":"Please reduce the length of the messages or completion"}}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte(windowChunk))
	}))
	return server
}

func hiveMeasureClient(url string) *Client {
	auth := &Auth{Provider: "hive", APIKey: "hive-test-key-0123456789"}
	opts := HiveOptions()
	opts.URL = url
	return NewClient(auth, opts)
}

// MeasureWindow reports the largest accepted max_tokens within 25 requests,
// and only the confirmed overflow response ends the search.
func checkWindowMeasurement(t *testing.T) {
	for _, limit := range []int{1048545, 65536, 3} {
		requests := 0
		server := measureServer(t, limit, &requests)
		tokens, err := hiveMeasureClient(server.URL).MeasureWindow(context.Background(), "deepseek-ai/deepseek-v4.1-flash-1017")
		server.Close()
		if err != nil || tokens != limit {
			t.Fatalf("limit %d: got %d, %v", limit, tokens, err)
		}
		if requests > 25 {
			t.Fatalf("limit %d took %d requests", limit, requests)
		}
	}
}

// A provider without the hook, a refused first probe, a rejected stream line,
// and every other status, connection, or cancellation failure stop without a
// number.
func checkWindowMeasurementFailures(t *testing.T) {
	requests := 0
	plain := measureServer(t, 1000, &requests)
	defer plain.Close()
	opts := HiveOptions()
	opts.URL = plain.URL
	opts.WindowOverflow = nil
	if _, err := NewClient(&Auth{Provider: "hive", APIKey: "k"}, opts).MeasureWindow(context.Background(), "m"); !errors.Is(err, ErrWindowUnmeasured) || requests != 0 {
		t.Fatalf("unmeasured preset made %d requests: %v", requests, err)
	}

	for _, tc := range []struct {
		name    string
		respond func(tokens int) (int, string)
	}{
		{"first probe refused", func(int) (int, string) {
			return http.StatusBadRequest, `{"error":{"message":"Please reduce the length of the messages or completion"}}`
		}},
		{"ordinary bad request", func(int) (int, string) {
			return http.StatusBadRequest, `{"error":{"message":"model is not supported"}}`
		}},
		{"ordinary bad request above the window", func(tokens int) (int, string) {
			if tokens > 1000 {
				return http.StatusBadRequest, `{"error":{"message":"model is not supported"}}`
			}
			return http.StatusOK, windowChunk
		}},
		{"ordinary bad request with the overflow wording outside the message", func(tokens int) (int, string) {
			if tokens > 1000 {
				return http.StatusBadRequest, `{"error":{"message":"model is not supported"},"diagnostic":"Please reduce the length of the messages or completion"}`
			}
			return http.StatusOK, windowChunk
		}},
		{"unauthorized", func(int) (int, string) { return http.StatusUnauthorized, "hive-test-key-0123456789" }},
		{"rate limited", func(int) (int, string) {
			return http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`
		}},
		{"server error above the window", func(tokens int) (int, string) {
			if tokens > 1000 {
				return http.StatusInternalServerError, `{"error":{"message":"Internal Server Error"}}`
			}
			return http.StatusOK, windowChunk
		}},
		{"not a chunk", func(int) (int, string) {
			return http.StatusOK, "data: {\"object\":\"chat.completion\",\"choices\":[]}\n\n"
		}},
		{"no stream line", func(int) (int, string) { return http.StatusOK, "\n\n" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					MaxTokens int `json:"max_tokens"`
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					t.Error("invalid measurement body")
				}
				status, text := tc.respond(body.MaxTokens)
				w.WriteHeader(status)
				w.Write([]byte(text))
			}))
			defer server.Close()
			tokens, err := hiveMeasureClient(server.URL).MeasureWindow(context.Background(), "zai-org/glm-5.3-flash")
			if tokens != 0 || err == nil {
				t.Fatalf("got %d, %v", tokens, err)
			}
			if strings.Contains(err.Error(), "hive-test-key-0123456789") {
				t.Fatalf("secret in error: %v", err)
			}
		})
	}

	down := HiveOptions()
	down.URL = "http://127.0.0.1:1/measure"
	if tokens, err := NewClient(&Auth{Provider: "hive", APIKey: "k"}, down).MeasureWindow(context.Background(), "m"); tokens != 0 || err == nil {
		t.Fatalf("connection failure: %d, %v", tokens, err)
	}

	checkWindowMeasurementEscapedWording(t)
	checkWindowMeasurementReaderScrubbed(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if tokens, err := hiveMeasureClient(plain.URL).MeasureWindow(ctx, "m"); tokens != 0 || err == nil {
		t.Fatalf("cancelled measurement: %d, %v", tokens, err)
	}
}

// A message spelling the confirmed wording with JSON escapes is the same
// overflow message and still ends the search at the window.
func checkWindowMeasurementEscapedWording(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MaxTokens int `json:"max_tokens"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid measurement body")
		}
		if body.MaxTokens > 777 {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"message":"Please reduce the length of the messages or complet\u0069on"}}`))
			return
		}
		w.Write([]byte(windowChunk))
	}))
	defer server.Close()
	if tokens, err := hiveMeasureClient(server.URL).MeasureWindow(context.Background(), "m"); tokens != 777 || err != nil {
		t.Fatalf("escaped wording: %d, %v", tokens, err)
	}
}

// A broken chunked trailer can echo a credential into the reader error. The
// measurement keeps the same redaction boundary as a completed stream.
func checkWindowMeasurementReaderScrubbed(t *testing.T) {
	token := "hive-test-key-0123456789"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, buffer, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		fmt.Fprintf(buffer, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n0\r\nbad trailer %s\r\n\r\n", token)
		if err := buffer.Flush(); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	tokens, err := hiveMeasureClient(server.URL).MeasureWindow(context.Background(), "m")
	if tokens != 0 || err == nil || !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("broken trailer: %d, %v", tokens, err)
	}
	if strings.Contains(err.Error(), token) || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("reader error was not scrubbed: %v", err)
	}
}

func checkCatalogCapabilitiesFailure(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"http", `private-token`, 500},
		{"json", `{"models":[`, 200},
		{"context", `{"models":[{"slug":"m","max_context_window":"private-token"}]}`, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			}))
			defer server.Close()
			auth := quotaAuth(t, "codex")
			auth.AccessToken = "private-token"
			models, err := NewClient(auth, Options{CatalogURL: server.URL, NoRefresh: true}).CatalogModels(context.Background())
			if models != nil || err == nil || strings.Contains(err.Error(), "private-token") {
				t.Fatal(models, err)
			}
		})
	}
}
