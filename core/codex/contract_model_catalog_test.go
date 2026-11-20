package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestModelCatalog(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"CatalogCapabilities", checkCatalogCapabilities},
		{"VertexPages", checkVertexModelPages},
		{"CodexCredentialCatalog", checkCodexCredentialCatalog},
		{"ListedModelCapabilities", checkListedModelCapabilities},
		{"CoralModelCapabilities", checkCoralModelCapabilities},
		{"CatalogCapabilitiesFailure", checkCatalogCapabilitiesFailure},
		{"WindowMeasurement", checkWindowMeasurement},
		{"WindowMeasurementFailures", checkWindowMeasurementFailures},
		{"ResponseProtocolMeasurement", checkResponseProtocolMeasurement},
		{"TerminalStateMeasurement", checkTerminalStateMeasurement},
		{"EffortMeasurement", checkEffortMeasurement},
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

func checkCodexCredentialCatalog(t *testing.T) {
	for _, key := range []bool{false, true} {
		t.Run(fmt.Sprint("key=", key), func(t *testing.T) {
			auth, endpoint := testAuth(), "https://chatgpt.com/backend-api/codex/models?client_version=0.159.0"
			body := `{"models":[{"slug":"oauth-model","max_context_window":123}]}`
			want := map[string]CatalogModel{"oauth-model": {ContextTokens: 123}}
			wantWindows := map[string]int{"oauth-model": 123}
			if key {
				auth, endpoint = codexKeyAuth(), "https://api.openai.com/v1/models"
				body = `{"data":[{"id":"key-model"},{"id":"other-key-model"},{"id":""}]}`
				want = map[string]CatalogModel{"key-model": {}, "other-key-model": {}}
				wantWindows = map[string]int{}
			}
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				bearer := auth.AccessToken
				if key {
					bearer = auth.APIKey
				}
				if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+bearer {
					t.Error("incorrect catalog method or authentication")
				}
				if key && (r.Header.Get("ChatGPT-Account-ID") != "" || r.Header.Get("OpenAI-Beta") != "") {
					t.Error("key catalog used OAuth headers")
				}
				fmt.Fprint(w, body)
			}))
			defer server.Close()
			client := NewClient(auth, CodexOptions(auth))
			transport := server.Client().Transport
			client.http.Transport = quotaTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != endpoint {
					return nil, fmt.Errorf("incorrect catalog target %s", req.URL)
				}
				local := req.Clone(req.Context())
				target := *req.URL
				target.Scheme, target.Host = "http", strings.TrimPrefix(server.URL, "http://")
				local.URL = &target
				return transport.RoundTrip(local)
			})
			models, err := client.CatalogModels(context.Background())
			if err != nil || calls != 1 || !reflect.DeepEqual(models, want) {
				t.Fatalf("models=%+v calls=%d err=%v", models, calls, err)
			}
			windows, err := client.Catalog(context.Background())
			if err != nil || calls != 2 || !reflect.DeepEqual(windows, wantWindows) {
				t.Fatalf("windows=%+v calls=%d err=%v", windows, calls, err)
			}
		})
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

const windowChunk = "data: {\"object\":\"chat.completion.chunk\",\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\ndata: {\"object\":\"chat.completion.chunk\",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":PROMPT,\"completion_tokens\":1}}\n\ndata: [DONE]\n\n"

func withPrompt(prompt int) string {
	return strings.ReplaceAll(windowChunk, "PROMPT", strconv.Itoa(prompt))
}

// Like Hive: a chunk stream while input plus output fits, and a numberless overflow 400 above it.
func measureServer(t *testing.T, limit int, requests *int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requests++
		var body struct {
			MaxTokens int `json:"max_tokens"`
			Messages  []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid measurement body")
		}
		prompt := 0
		for _, message := range body.Messages {
			prompt += utf8.RuneCountInString(message.Content)
		}
		if prompt+body.MaxTokens > limit {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"message":"Please reduce the length of the messages or completion"}}`))
			return
		}
		w.Write([]byte(withPrompt(prompt)))
	}))
}

func hiveMeasureClient(url string) *Client {
	auth := &Auth{Provider: "hive", APIKey: "hive-test-key-0123456789"}
	opts := HiveOptions()
	opts.URL = url
	return NewClient(auth, opts)
}

func checkWindowMeasurement(t *testing.T) {
	for _, limit := range []int{1048545, 65536, 3} {
		requests := 0
		server := measureServer(t, limit, &requests)
		tokens, err := hiveMeasureClient(server.URL).MeasureWindow(context.Background(), "deepseek-ai/deepseek-v4.1-flash-1017")
		server.Close()
		// The prompt "hi" is two input tokens, so the window is limit itself.
		if err != nil || tokens != limit {
			t.Fatalf("limit %d: got %d, %v", limit, tokens, err)
		}
		if requests > 25 {
			t.Fatalf("limit %d took %d requests", limit, requests)
		}
	}
}

// A Responses preset uses its own encoder, so the output limit travels as max_output_tokens.
func checkResponseProtocolMeasurement(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MaxOutputTokens int `json:"max_output_tokens"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid measurement body")
		}
		if body.MaxOutputTokens > 4096 {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"message":"maximum context length is 4100 tokens"}}`))
			return
		}
		w.Write([]byte("event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":4,\"output_tokens\":1}}}\n\n"))
	}))
	defer server.Close()
	opts := XAIOptions()
	opts.URL = server.URL
	client := NewClient(&Auth{Provider: "xai", APIKey: "xai-test-key-0123456789"}, opts)
	if tokens, err := client.MeasureWindow(context.Background(), "grok"); tokens != 4100 || err != nil {
		t.Fatalf("responses window: %d, %v", tokens, err)
	}
}

// An incomplete terminal is an accepted probe; a Responses response.failed is not.
func checkTerminalStateMeasurement(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MaxTokens int `json:"max_tokens"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid measurement body")
		}
		if body.MaxTokens > 800 {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"message":"Please reduce the length of the messages or completion"}}`))
			return
		}
		w.Write([]byte("data: {\"object\":\"chat.completion.chunk\",\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}],\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":1}}\n\ndata: [DONE]\n\n"))
	}))
	defer server.Close()
	// The prompt "hi" is two input tokens, so an accepted limit of 800 is 802.
	if tokens, err := hiveMeasureClient(server.URL).MeasureWindow(context.Background(), "m"); tokens != 802 || err != nil {
		t.Fatalf("incomplete terminal: %d, %v", tokens, err)
	}

	failed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MaxOutputTokens int `json:"max_output_tokens"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if body.MaxOutputTokens > 4096 {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"message":"maximum context length is 4100 tokens"}}`))
			return
		}
		w.Write([]byte("event: response.failed\ndata: {\"response\":{\"error\":{\"code\":\"server_error\",\"message\":\"upstream\"}}}\n\n"))
	}))
	defer failed.Close()
	opts := XAIOptions()
	opts.URL = failed.URL
	client := NewClient(&Auth{Provider: "xai", APIKey: "xai-test-key-0123456789"}, opts)
	if tokens, err := client.MeasureWindow(context.Background(), "grok"); tokens != 0 || err == nil {
		t.Fatalf("responses failed terminal: %d, %v", tokens, err)
	}
}

// One failure, or every strength refused, ends the measurement without a list.
func checkEffortMeasurement(t *testing.T) {
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ReasoningEffort string `json:"reasoning_effort"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid measurement body")
		}
		seen = append(seen, body.ReasoningEffort)
		if body.ReasoningEffort == "xhigh" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"message":"unsupported reasoning effort"}}`))
			return
		}
		w.Write([]byte(withPrompt(2)))
	}))
	defer server.Close()
	levels, err := hiveMeasureClient(server.URL).MeasureEfforts(context.Background(), "m")
	if err != nil || !reflect.DeepEqual(levels, []string{"low", "medium", "high", "max"}) {
		t.Fatalf("efforts %v: %v", levels, err)
	}
	if !reflect.DeepEqual(seen, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("probed %v", seen)
	}

	none := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"unsupported reasoning effort"}}`))
	}))
	defer none.Close()
	if levels, err := hiveMeasureClient(none.URL).MeasureEfforts(context.Background(), "m"); levels != nil || !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("every strength refused: %v, %v", levels, err)
	}

	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ReasoningEffort string `json:"reasoning_effort"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if body.ReasoningEffort == "medium" {
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(`{"error":{"message":"slow down"}}`))
			return
		}
		w.Write([]byte(withPrompt(2)))
	}))
	defer broken.Close()
	if levels, err := hiveMeasureClient(broken.URL).MeasureEfforts(context.Background(), "m"); levels != nil || !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("outage during efforts: %v, %v", levels, err)
	}
}

func checkWindowMeasurementFailures(t *testing.T) {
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
		{"ordinary bad request in the middle of the search", func(tokens int) (int, string) {
			switch {
			case tokens == 1:
				return http.StatusOK, withPrompt(2)
			case tokens == measureCeiling:
				return http.StatusBadRequest, `{"error":{"message":"Please reduce the length of the messages or completion"}}`
			}
			return http.StatusBadRequest, `{"error":{"message":"model is not supported"}}`
		}},
		{"ordinary bad request with the overflow wording outside the message", func(tokens int) (int, string) {
			if tokens > 1000 {
				return http.StatusBadRequest, `{"error":{"message":"model is not supported"},"diagnostic":"Please reduce the length of the messages or completion"}`
			}
			return http.StatusOK, withPrompt(2)
		}},
		{"unauthorized", func(int) (int, string) { return http.StatusUnauthorized, "hive-test-key-0123456789" }},
		{"rate limited", func(int) (int, string) {
			return http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`
		}},
		{"server error in the middle of the search", func(tokens int) (int, string) {
			switch {
			case tokens == 1:
				return http.StatusOK, withPrompt(2)
			case tokens == measureCeiling:
				return http.StatusBadRequest, `{"error":{"message":"Please reduce the length of the messages or completion"}}`
			}
			return http.StatusInternalServerError, `{"error":{"message":"Internal Server Error"}}`
		}},
		// A server that ignores the output limit never proves an overflow, so the search must report no number.
		{"always accepting", func(int) (int, string) { return http.StatusOK, withPrompt(2) }},
		// A content-filter finish is not an accepted probe, so it must not yield a window.
		{"failed terminal instead of incomplete", func(tokens int) (int, string) {
			if tokens > 1000 {
				return http.StatusBadRequest, `{"error":{"message":"Please reduce the length of the messages or completion"}}`
			}
			return http.StatusOK, "data: {\"object\":\"chat.completion.chunk\",\"choices\":[{\"delta\":{},\"finish_reason\":\"content_filter\"}]}\n\ndata: [DONE]\n\n"
		}},
		{"not a chunk", func(int) (int, string) {
			return http.StatusOK, "data: {\"object\":\"chat.completion\",\"choices\":[]}\n\ndata: [DONE]\n\n"
		}},
		{"no stream line", func(int) (int, string) { return http.StatusOK, "\n\n" }},
		{"failed stream", func(int) (int, string) {
			return http.StatusOK, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"error\":{\"code\":\"server_error\",\"message\":\"upstream\"}}\n\ndata: [DONE]\n\n"
		}},
		// Without the terminal-state check this first probe would yield a number the model never finished.
		{"failed stream at the first probe", func(tokens int) (int, string) {
			if tokens == 1 {
				return http.StatusOK, "data: {\"choices\":[{\"delta\":{}}],\"error\":{\"code\":\"content_filter\",\"message\":\"blocked\"}}\n\ndata: [DONE]\n\n"
			}
			if tokens > 1000 {
				return http.StatusBadRequest, `{"error":{"message":"Please reduce the length of the messages or completion"}}`
			}
			return http.StatusOK, withPrompt(2)
		}},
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
	if tokens, err := hiveMeasureClient("http://127.0.0.1:1/measure").MeasureWindow(ctx, "m"); tokens != 0 || err == nil {
		t.Fatalf("cancelled measurement: %d, %v", tokens, err)
	}
}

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
		w.Write([]byte(withPrompt(2)))
	}))
	defer server.Close()
	if tokens, err := hiveMeasureClient(server.URL).MeasureWindow(context.Background(), "m"); tokens != 779 || err != nil {
		t.Fatalf("escaped wording: %d, %v", tokens, err)
	}
}

// A broken chunked trailer can echo a credential into the reader error.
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
