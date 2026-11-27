//theora:reads core/codex/testdata/**

package codex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestResponsesProtocol(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"RequestBodyMatchesDesign", checkRequestBodyMatchesDesign},
		{"CacheIdentity", checkResponsesCacheIdentity},
		{"DecodeStreamFixtures", checkDecodeStreamFixtures},
		{"ServedModels", checkResponsesServedModels},
		{"ModelHeaders", checkResponseModelHeaders},
		{"ModelHeaderErrors", checkResponseModelHeaderErrors},
		{"ImageItemRoundTrip", checkImageItemRoundTrip},
		{"ResponsesBodyOutputSchema", checkResponsesBodyOutputSchema},
		{"XAIOptionsMatchDesign", checkXAIOptionsMatchDesign},
		{"CoralWireAndReasoning", checkCoralWireAndReasoning},
		{"ServiceTierDefaultNotSent", checkServiceTierDefaultNotSent},
		{"RefreshOutputLimit", checkResponsesRefreshOutputLimit},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkResponsesCacheIdentity(t *testing.T) {
	project := fmt.Sprintf("project:%x", sha256.Sum256([]byte("/projects/one")))
	other := fmt.Sprintf("project:%x", sha256.Sum256([]byte("/projects/two")))
	chat := project + "/design-chat:42"
	task := project + "/cache-goal/wire-cache-id/a1/implement"
	for _, tc := range []struct {
		name, cache, run, source string
		refresh                  bool
	}{
		{"chat", chat, project + "/101", chat, false},
		{"chat followup", chat, project + "/102", chat, false},
		{"other chat", project + "/design-chat:43", project + "/103", project + "/design-chat:43", false},
		{"task", task, project + "/201", task, false},
		{"other project", other + "/cache-goal/wire-cache-id/a1/implement", other + "/201", other + "/cache-goal/wire-cache-id/a1/implement", false},
		{"other role", project + "/cache-goal/wire-cache-id/a1/review", project + "/202", project + "/cache-goal/wire-cache-id/a1/review", false},
		{"RunID", "", task, task, false},
		{"refresh", task, project + "/203", task, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := fmt.Sprintf("%x", sha256.Sum256([]byte(tc.source)))
			for _, key := range []bool{true, false} {
				t.Run(fmt.Sprint("key=", key), func(t *testing.T) {
					auth := testAuth()
					if key {
						auth = codexKeyAuth()
					}
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						var body map[string]any
						if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
							t.Error(err)
							http.Error(w, "invalid JSON", http.StatusBadRequest)
							return
						}
						id, _ := body["prompt_cache_key"].(string)
						if len(id) > 64 {
							http.Error(w, "Invalid 'prompt_cache_key': string too long. Expected a string with maximum length 64", http.StatusBadRequest)
							return
						}
						if id != want {
							t.Errorf("prompt_cache_key = %q; want %q", id, want)
						}
						if !key && r.Header.Get("session_id") != id {
							t.Errorf("session_id = %q; body key = %q", r.Header.Get("session_id"), id)
						}
						respondText(t, w)
					}))
					defer server.Close()
					opts := CodexOptions(auth)
					opts.URL = server.URL
					req := Request{Model: "m", CacheKey: tc.cache, RunID: tc.run, Refresh: tc.refresh,
						Items: []Item{{Kind: "message", Role: "user", Text: "hello"}}}
					got, err := NewClient(auth, opts).Complete(context.Background(), req)
					if err != nil || got.Status != "completed" {
						t.Fatalf("response = %+v; error = %v", got, err)
					}
				})
			}
		})
	}
}

func checkSharedFailureCodes(t *testing.T) {
	for _, tc := range []struct {
		code string
		want error
	}{
		{"usage_limit_reached", &ErrQuotaReached{}},
		{"insufficient_quota", &ErrCreditExhausted{}},
		{"credit_balance_exhausted", &ErrCreditExhausted{}},
		{"organization_spend_limit_exceeded", &ErrCreditExhausted{}},
		{"project_spend_limit_exceeded", &ErrCreditExhausted{}},
		{"organization_usage_limit_exceeded", &ErrCreditExhausted{}},
		{"insufficient_credits", &ErrCreditExhausted{}},
		{"enforced_spend_limit_reached", &ErrCreditExhausted{}},
		{"usage_not_included", &ErrProviderRejected{}},
		{"context_length_exceeded", ErrContextOverflow},
		{"rate_limit_exceeded", &ErrQuotaReached{}},
		{"refusal", &ErrRequestRejected{}},
		{"content_policy", &ErrRequestRejected{}},
		{"", &ErrRequestRejected{}},
	} {
		t.Run(tc.code, func(t *testing.T) {
			client, waits := scriptedClient(t, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, failedEvent(tc.code, "diagnostic test-access"))
			})
			resp, err := client.Complete(t.Context(), Request{Model: "m"})
			if err != nil || resp.Status != "failed" || len(*waits) != 0 {
				t.Fatalf("response=%+v waits=%v error=%v", resp, *waits, err)
			}
			streamErr := FailedResponseError(resp)
			assertFailureCode(t, streamErr, tc.want)
			checkFailureCodeHTTP(t, tc.code, tc.want)
		})
	}
}

func checkFailureCodeHTTP(t *testing.T, code string, want error) {
	for _, preset := range []struct {
		name, field string
		opts        Options
	}{
		{"OAuth", "type", CodexOptions(testAuth())},
		{"OAuth", "code", CodexOptions(testAuth())},
		{"key", "type", CodexOptions(codexKeyAuth())},
		{"key", "code", CodexOptions(codexKeyAuth())},
		{"coral", "code", CoralOptions()},
	} {
		t.Run(preset.name+"/"+preset.field, func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"error":{%q:%q,"message":"diagnostic test-access"}}`, preset.field, code))
			_, calls, delays, httpErr := runLimit(t, preset.opts, 429, nil, body, 1)
			if code == "rate_limit_exceeded" || reflect.TypeOf(want) == reflect.TypeOf(&ErrRequestRejected{}) {
				if httpErr != nil || calls != 2 || len(delays) != 1 {
					t.Fatalf("HTTP retry: calls=%d waits=%v error=%v", calls, delays, httpErr)
				}
				return
			}
			assertFailureCode(t, httpErr, want)
			if calls != 1 || len(delays) != 0 {
				t.Fatalf("calls=%d waits=%v", calls, delays)
			}
		})
	}
}

func assertFailureCode(t *testing.T, got, want error) {
	t.Helper()
	if (want == ErrContextOverflow && !errors.Is(got, want)) || (want != ErrContextOverflow && reflect.TypeOf(got) != reflect.TypeOf(want)) {
		t.Fatalf("error=%T %v; want %T", got, got, want)
	}
	if !strings.Contains(got.Error(), "diagnostic") || strings.Contains(got.Error(), "test-access") {
		t.Fatalf("unsafe or missing diagnostic: %v", got)
	}
}

func checkResponsesRefreshOutputLimit(t *testing.T) {
	for _, enc := range []struct {
		name string
		fn   func(Request) ([]byte, error)
	}{{"codex", requestBody}, {"xai", XAIOptions().Encode}, {"coral", CoralOptions().Encode}} {
		t.Run(enc.name, func(t *testing.T) {
			checkRefreshOutputLimit(t, enc.fn, "max_output_tokens")
		})
	}
}

func checkRefreshOutputLimit(t *testing.T, encode func(Request) ([]byte, error), key string) {
	for _, cap := range []int{0, 23} {
		request := Request{Model: "m", Effort: "high", ServiceTier: "priority", Instructions: "rules", RunID: "run", CacheKey: "cache",
			Items: []Item{{Kind: "message", Role: "user", Text: "hello"},
				{Kind: "function_call", CallID: "c", Name: "read", Arguments: "{}"},
				{Kind: "function_call_output", CallID: "c", Output: "contents"}},
			Tools:        []ToolSpec{{Name: "read", Description: "read file", Parameters: json.RawMessage(`{"type":"object"}`)}},
			OutputSchema: json.RawMessage(`{"type":"object"}`), Refresh: true, MaxOutputTokens: cap}
		got, err := encode(request)
		if err != nil {
			t.Fatal(err)
		}
		wantCap := cap
		if wantCap == 0 {
			wantCap = 16
		}
		var body map[string]any
		if err := json.Unmarshal(got, &body); err != nil {
			t.Fatal(err)
		}
		if body[key] != float64(wantCap) {
			t.Fatalf("%s = %v; want %d", key, body[key], wantCap)
		}
		request.Refresh, request.MaxOutputTokens = false, wantCap
		want, err := encode(request)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("refresh changed the rest of the body: %s != %s; %v", got, want, err)
		}
	}
}

func checkRequestBodyMatchesDesign(t *testing.T) {
	request := Request{Provider: "codex", Model: "chosen-model", Effort: "chosen-effort", Instructions: "rules", RunID: "g/t/a1/implement",
		Items: []Item{
			{Kind: "message", Role: "user", Text: "hello"}, {Kind: "message", Role: "assistant", Text: "answer"},
			{Kind: "function_call", CallID: "c", Name: "read", Arguments: `{"path":"x"}`},
			{Kind: "function_call_output", CallID: "c", Output: "contents"},
			{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","encrypted_content":"opaque","id":"rs1","summary":[]}`)},
		}, Tools: []ToolSpec{{Name: "read", Description: "read a file", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`)}},
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Error(r.Method)
		}
		for key, want := range map[string]string{"Authorization": "Bearer test-access", "ChatGPT-Account-ID": "acct", "Content-Type": "application/json", "Accept": "text/event-stream", "OpenAI-Beta": "responses=experimental", "Originator": "codex_cli_rs", "User-Agent": "codex_cli_rs", "session_id": "599ad7f5a5afc72efc28e4673f47a8ea08ac04f55981989203356f613786da76"} {
			if got := r.Header.Get(key); got != want {
				t.Errorf("header %s = %q want %q", key, got, want)
			}
		}
		var got, want any
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		json.Unmarshal([]byte(`{"model":"chosen-model","instructions":"rules","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"answer"}]},{"type":"function_call","call_id":"c","name":"read","arguments":"{\"path\":\"x\"}"},{"type":"function_call_output","call_id":"c","output":"contents"},{"type":"reasoning","encrypted_content":"opaque","id":"rs1","summary":[]}],"tools":[{"type":"function","name":"read","description":"read a file","parameters":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]},"strict":false}],"tool_choice":"auto","parallel_tool_calls":true,"prompt_cache_key":"599ad7f5a5afc72efc28e4673f47a8ea08ac04f55981989203356f613786da76","reasoning":{"effort":"chosen-effort","summary":"auto"},"store":false,"stream":true,"include":["reasoning.encrypted_content"]}`), &want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("body mismatch: %#v", got)
		}
		respondText(t, w)
	}))
	defer s.Close()
	for _, preset := range []bool{false, true} {
		auth := testAuth()
		opts := Options{}
		if preset {
			opts = CodexOptions(auth)
			if opts.URL != "https://chatgpt.com/backend-api/codex/responses" {
				t.Fatal(opts.URL)
			}
		}
		opts.URL = s.URL
		response, err := NewClient(auth, opts).Complete(context.Background(), request)
		if err != nil || response.Status != "completed" {
			t.Fatalf("preset %t: %+v %v", preset, response, err)
		}
	}
}

func checkDecodeStreamFixtures(t *testing.T) {
	for _, tc := range []struct {
		file, status string
		usage        Usage
		count        int
	}{
		{"text", "completed", Usage{Input: 21, Output: 2, CachedInput: 8, Known: UsageKnown{Input: true, Output: true, CachedInput: true}}, 1},
		{"function", "completed", Usage{Input: 31, Output: 7, CachedInput: 16, Known: UsageKnown{Input: true, Output: true, CachedInput: true}}, 2},
		{"failed", "failed", Usage{Known: UsageKnown{}}, 0},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + tc.file + ".sse")
			if err != nil {
				t.Fatal(err)
			}
			response, err := decodeProgress(strings.NewReader(string(data)), nil)
			if err != nil || response.Status != tc.status || !reflect.DeepEqual(response.Usage, tc.usage) || len(response.Items) != tc.count {
				t.Fatalf("response = %+v, error = %v", response, err)
			}
			switch tc.file {
			case "text":
				if response.Items[0].Text != "pong" || response.Items[0].Role != "assistant" {
					t.Fatal(response.Items)
				}
			case "function":
				assertFunctionItems(t, response.Items)
			case "failed":
				if response.Error != "model denied" {
					t.Fatal(response.Error)
				}
			}
		})
	}
}

func checkResponsesServedModels(t *testing.T) {
	for _, tc := range []struct {
		name, stream, status string
		served               []string
	}{
		{"changed", "event: response.created\ndata: {\"response\":{\"model\":\"B\"}}\n\n" +
			"event: response.in_progress\ndata: {\"response\":{\"model\":\"B\"}}\n\n" +
			"event: response.completed\ndata: {\"response\":{\"model\":\"A\"}}\n\n", "completed", []string{"B", "A"}},
		{"same", "event: response.created\ndata: {\"response\":{\"model\":\"A\"}}\n\n" +
			"event: response.in_progress\ndata: {\"response\":{\"model\":\"A\"}}\n\n" +
			"event: response.completed\ndata: {\"response\":{\"model\":\"A\"}}\n\n", "completed", []string{"A"}},
		{"other events", "data: {\"type\":\"response.custom\",\"response\":{\"model\":\"B\",\"usage\":\"other shape\"}}\n\n" +
			"event: response.output_item.done\ndata: {\"item\":{\"type\":\"message\"},\"response\":{\"model\":\"C\"}}\n\n" +
			"event: response.completed\ndata: {\"response\":{\"model\":\"A\"}}\n\n", "completed", []string{"B", "C", "A"}},
		{"failed", "event: response.created\ndata: {\"response\":{\"model\":\"\"}}\n\n" +
			"event: response.failed\ndata: {\"response\":{\"model\":\"B\",\"error\":{\"message\":\"denied\"}}}\n\n", "failed", []string{"B"}},
		{"incomplete", "event: response.custom\ndata: ignored-invalid-json\n\n" +
			"event: response.incomplete\ndata: {\"response\":{\"model\":\" Model \"}}\n\n", "incomplete", []string{" Model "}},
		{"absent", "event: response.completed\ndata: {\"response\":{}}\n\n", "completed", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeProgress(strings.NewReader(tc.stream), nil)
			if err != nil || got.Status != tc.status || !reflect.DeepEqual(got.Served, tc.served) {
				t.Fatalf("response %+v error %v, want served %v", got, err, tc.served)
			}
		})
	}
}

func checkResponseModelHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("openai-model", "header-A")
		w.Header().Add("OPENAI-MODEL", "header-B")
		w.Header().Set("x-mODeLs-etag", "etag-value")
		w.Header().Set("x-codex-safety-buffering-faster-model", "candidate")
		w.Header().Set("x-other", "ignore")
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte("event: response.created\ndata: {\"response\":{\"model\":\"body-B\"}}\n\nevent: response.completed\ndata: {\"response\":{\"model\":\"body-A\"}}\n\n"))
	}))
	defer server.Close()
	got, err := NewClient(testAuth(), Options{URL: server.URL}).Complete(context.Background(), Request{Model: "requested"})
	want := map[string][]string{"Openai-Model": {"header-A", "header-B"}, "X-Models-Etag": {"etag-value"},
		"X-Codex-Safety-Buffering-Faster-Model": {"candidate"}}
	if err != nil || got.Status != "completed" || !reflect.DeepEqual(got.Served, []string{"body-B", "body-A"}) ||
		!reflect.DeepEqual(got.ModelHeaders, want) {
		t.Fatalf("response %+v error %v, want headers %v", got, err, want)
	}
	raw, err := json.Marshal(got)
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &fields) != nil || string(fields["Served"]) != `["body-B","body-A"]` ||
		string(fields["ModelHeaders"]) == "" {
		t.Fatalf("encoded response %s error %v", raw, err)
	}
	bare, err := json.Marshal(Response{})
	if err != nil {
		t.Fatal(err)
	}
	fields = nil
	if err := json.Unmarshal(bare, &fields); err != nil || fields["Served"] != nil || fields["ModelHeaders"] != nil {
		t.Fatalf("empty response encoded as %s, error %v", bare, err)
	}
}

func checkResponseModelHeaderErrors(t *testing.T) {
	decodeErr := errors.New("decode failed")
	client := NewClient(testAuth(), Options{Decode: func(io.Reader, StreamObserver) (Response, error) {
		return Response{Model: "requested", Served: []string{"body"}, Usage: Usage{Input: 7}}, decodeErr
	}})
	headers := http.Header{"oPeNaI-mOdEl": {" raw ", "B", "B", ""}, "X-mOdELs-ETag": {"etag"}, "other": {"skip"}}
	resp := &http.Response{StatusCode: 299, Header: headers, Body: io.NopCloser(strings.NewReader(""))}
	got, err := client.readResponse(context.Background(), resp, nil, nil)
	want := map[string][]string{"oPeNaI-mOdEl": {" raw ", "B", "B", ""}, "X-mOdELs-ETag": {"etag"}}
	if err != decodeErr || got.Model != "requested" || !reflect.DeepEqual(got.Served, []string{"body"}) ||
		got.Usage.Input != 7 || !reflect.DeepEqual(got.ModelHeaders, want) {
		t.Fatalf("response %+v error %v, want headers %v", got, err, want)
	}
	headers["oPeNaI-mOdEl"][0] = "changed"
	if got.ModelHeaders["oPeNaI-mOdEl"][0] != " raw " {
		t.Fatalf("headers alias transport storage: %v", got.ModelHeaders)
	}
	resp.StatusCode, resp.Body = http.StatusBadRequest, io.NopCloser(strings.NewReader("denied"))
	got, err = client.readResponse(context.Background(), resp, nil, nil)
	var rejected *ErrRequestRejected
	if !errors.As(err, &rejected) || rejected.Status != http.StatusBadRequest || !reflect.DeepEqual(got, Response{}) {
		t.Fatalf("rejection response %+v error %v", got, err)
	}
}

func checkImageItemRoundTrip(t *testing.T) {
	t.Parallel()
	item := Item{Kind: "message", Role: "user", Text: "look", Images: []Image{
		{Mime: "image/png", Data: []byte{1, 2, 3}},
		{Mime: "image/jpeg", Data: []byte{0, 255}},
	}}
	want := `{"content":[{"text":"look","type":"input_text"},{"image_url":"data:image/png;base64,AQID","type":"input_image"},{"image_url":"data:image/jpeg;base64,AP8=","type":"input_image"}],"role":"user","type":"message"}`
	data, err := json.Marshal(item)
	if err != nil || string(data) != want {
		t.Fatalf("item=%s error=%v", data, err)
	}
	var decoded Item
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, item) {
		t.Fatalf("decoded=%+v want=%+v", decoded, item)
	}
	again, err := json.Marshal(decoded)
	if err != nil || !bytes.Equal(data, again) {
		t.Fatalf("round trip=%s error=%v", again, err)
	}
	for _, include := range []bool{true, false} {
		body, err := responsesBody(Request{Items: []Item{item}}, include)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(body, &fields); err != nil {
			t.Fatal(err)
		}
		if string(fields["input"]) != "["+want+"]" {
			t.Fatalf("include=%t input=%s", include, fields["input"])
		}
	}
}

func checkResponsesBodyOutputSchema(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","additionalProperties":false,"required":["notes"],"properties":{"notes":{"type":["array","null"],"items":{"type":"string"}}}}`)
	var wantSchema any
	if err := json.Unmarshal(schema, &wantSchema); err != nil {
		t.Fatal(err)
	}
	encodes := []struct {
		name string
		fn   func(Request) ([]byte, error)
	}{
		{"codex", requestBody},
		{"xai", XAIOptions().Encode},
	}
	for _, enc := range encodes {
		t.Run(enc.name, func(t *testing.T) {
			base := Request{Model: "m", Effort: "high", Instructions: "rules", RunID: "run",
				Tools: []ToolSpec{{Name: "read", Parameters: json.RawMessage(`{"type":"object"}`)}}}
			assertResponsesBodyOmitsText(t, enc.fn, base)
			empty := base
			empty.OutputSchema = json.RawMessage{}
			assertResponsesBodyOmitsText(t, enc.fn, empty)
			with := base
			with.OutputSchema = schema
			assertResponsesBodyTextFormat(t, enc.fn, with, wantSchema)
			assertResponsesBodyTextFormat(t, enc.fn, Request{Model: "m", OutputSchema: schema}, wantSchema)
		})
	}
}

func checkCoralWireAndReasoning(t *testing.T) {
	for _, tc := range []struct {
		provider, base, confirm string
		opts                    Options
	}{
		{"coral", "https://inference.coralbricks.ai/v1", "", CoralOptions()},
		{"tokenharbor", "https://tokenharbor.ai/v1", "true", TokenHarborOptions()},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			opts := tc.opts
			if opts.URL != tc.base+"/responses" || opts.ModelsURL != tc.base+"/models" || opts.QuotaFromHeaders != nil {
				t.Fatalf("wrong preset: %+v", opts)
			}
			if tc.provider == "tokenharbor" && (opts.QuotaURL != "" || opts.Quota != nil) {
				t.Fatal("Token Harbor must not query quota")
			}
			auth := &Auth{Provider: tc.provider, APIKey: "fixture-api-key-1234"}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer "+auth.APIKey || r.UserAgent() == "" {
					t.Error("incorrect endpoint or credentials")
				}
				if got := r.Header.Get("x-th-confirm-spend"); got != tc.confirm {
					t.Errorf("spend confirmation = %q; want %q", got, tc.confirm)
				}
				for _, key := range []string{"x-api-key", "anthropic-workspace-id", "ChatGPT-Account-ID", "OpenAI-Beta", "Originator", "session_id"} {
					if _, ok := r.Header[http.CanonicalHeaderKey(key)]; ok {
						t.Errorf("unexpected header %s", key)
					}
				}
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				for _, key := range []string{"include", "tool_choice"} {
					if _, ok := body[key]; ok {
						t.Errorf("unexpected field %s", key)
					}
				}
				w.Write([]byte("event: response.reasoning_summary_text.delta\ndata: {\"delta\":\"thinking\",\"output_index\":0,\"summary_index\":0}\n\n"))
				w.Write([]byte("event: response.output_item.done\ndata: {\"item\":{\"type\":\"reasoning\",\"id\":\"rs_coral\",\"encrypted_content\":\"opaque\"}}\n\n"))
				w.Write([]byte(partialStream))
				w.Write([]byte("event: response.output_item.done\ndata: {\"item\":{\"type\":\"function_call\",\"call_id\":\"c\",\"name\":\"read\",\"arguments\":\"{}\"}}\n\nevent: response.completed\ndata: {\"response\":{}}\n\n"))
			}))
			defer server.Close()
			opts.URL = server.URL + "/v1/responses"
			var summary string
			got, err := NewClient(auth, opts).Complete(context.Background(), Request{Observer: func(event StreamEvent) error {
				if event.Op == "append" && event.Kind == "summary" {
					summary += event.Text
				}
				return nil
			}})
			want := []Item{{Kind: "message", Role: "assistant", Text: "partial"}, {Kind: "function_call", CallID: "c", Name: "read", Arguments: "{}"}}
			if err != nil || got.Status != "completed" || !reflect.DeepEqual(got.Items, want) || summary != "thinking" {
				t.Fatalf("result=%+v summary=%q err=%v", got, summary, err)
			}
		})
	}
}

func checkXAIOptionsMatchDesign(t *testing.T) {
	opts := XAIOptions()
	if opts.URL != "https://api.x.ai/v1/responses" || len(opts.Headers("run-7")) != 0 {
		t.Fatalf("wrong xAI preset: %+v", opts)
	}
	for _, tc := range []struct {
		name  string
		tools []ToolSpec
	}{
		{name: "nil tools"},
		{name: "empty tools", tools: []ToolSpec{}},
		{name: "with tools", tools: []ToolSpec{{Name: "read", Parameters: json.RawMessage(`{"type":"object"}`)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := opts.Encode(Request{Tools: tc.tools})
			if err != nil {
				t.Fatal(err)
			}
			var body map[string]any
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			choice, present := body["tool_choice"]
			if len(tc.tools) == 0 {
				if present {
					t.Fatalf("tool_choice must be absent without tools: %s", raw)
				}
			} else if !present || choice != "auto" {
				t.Fatalf("tool_choice must be auto with tools: %s", raw)
			}
		})
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" {
			t.Errorf("request: %s %s", r.Method, r.URL.Path)
		}
		for _, key := range []string{"ChatGPT-Account-ID", "OpenAI-Beta", "Originator", "session_id"} {
			if _, present := r.Header[http.CanonicalHeaderKey(key)]; present {
				t.Errorf("unexpected Codex header %s", key)
			}
		}
		for key, want := range map[string]string{"Authorization": "Bearer test-access", "Content-Type": "application/json", "Accept": "text/event-stream"} {
			if r.Header.Get(key) != want {
				t.Errorf("header %s: %q", key, r.Header.Get(key))
			}
		}
		var got, want any
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		json.Unmarshal([]byte(`{"model":"selected-grok","instructions":"rules","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]},{"type":"reasoning","encrypted_content":"opaque","summary":[]},{"type":"function_call","call_id":"c","name":"read","arguments":"{}"},{"type":"function_call_output","call_id":"c","output":"contents"}],"tools":[{"type":"function","name":"read","description":"read file","parameters":{"type":"object"},"strict":false}],"tool_choice":"auto","parallel_tool_calls":true,"prompt_cache_key":"b4c05df04575822cec8550e9491c58e1853967c7e24ac0c58ef62a3a7b7defdf","reasoning":{"effort":"high","summary":"auto"},"store":false,"stream":true}`), &want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("body mismatch: %#v", got)
		}
		raw, err := os.ReadFile("testdata/function.sse")
		if err != nil {
			t.Error(err)
		}
		w.Write(raw)
	}))
	defer s.Close()
	opts.URL = s.URL + "/v1/responses"
	auth := testAuth()
	auth.Provider, auth.AccountID = "xai", ""
	resp, err := NewClient(auth, opts).Complete(context.Background(), Request{
		Provider: "xai", Model: "selected-grok", Effort: "high", Instructions: "rules", RunID: "run-7",
		Items: []Item{{Kind: "message", Role: "user", Text: "hello"},
			{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","encrypted_content":"opaque","summary":[]}`)},
			{Kind: "function_call", CallID: "c", Name: "read", Arguments: "{}"},
			{Kind: "function_call_output", CallID: "c", Output: "contents"}},
		Tools: []ToolSpec{{Name: "read", Description: "read file", Parameters: json.RawMessage(`{"type":"object"}`)}},
	})
	if err != nil || resp.Status != "completed" || !reflect.DeepEqual(resp.Usage, Usage{Input: 31, Output: 7, CachedInput: 16, Known: UsageKnown{Input: true, Output: true, CachedInput: true}}) || len(resp.Items) != 2 {
		t.Fatalf("%+v %v", resp, err)
	}
	assertFunctionItems(t, resp.Items)
}

func checkServiceTierDefaultNotSent(t *testing.T) {
	for _, test := range []struct {
		provider, tier string
		present        bool
	}{
		{"codex", "priority", true},
		{"codex", "fast", true},
		{"codex", " arbitrary value ", true},
		{"codex", "", false},
		{"codex", "default", false},
		{"xai", "default", false},
		{"xai", "priority", false},
		{"xai", "", false},
	} {
		t.Run(test.provider+"/"+test.tier, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				value, present := body["service_tier"]
				if present != test.present || (present && value != test.tier) {
					t.Errorf("service_tier = %#v (present %t); want %q (present %t)", value, present, test.tier, test.present)
				}
				respondText(t, w)
			}))
			defer server.Close()
			auth := testAuth()
			opts := CodexOptions(auth)
			if test.provider == "xai" {
				auth.Provider = "xai"
				opts = XAIOptions()
			}
			opts.URL = server.URL
			resp, err := NewClient(auth, opts).Complete(context.Background(), Request{Provider: test.provider, Model: "model", ServiceTier: test.tier})
			if err != nil || resp.Status != "completed" {
				t.Fatalf("response = %#v, %v", resp, err)
			}
		})
	}
}

func assertResponsesBodyTextFormat(t *testing.T, encode func(Request) ([]byte, error), with Request, wantSchema any) {
	raw, err := encode(with)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	text, _ := got["text"].(map[string]any)
	format, _ := text["format"].(map[string]any)
	if len(text) != 1 || len(format) != 4 || format["type"] != "json_schema" || format["name"] != "output" || format["strict"] != true || !reflect.DeepEqual(format["schema"], wantSchema) {
		t.Fatalf("text.format = %#v", text)
	}
	delete(got, "text")
	without := with
	without.OutputSchema = nil
	bare, err := encode(without)
	if err != nil {
		t.Fatal(err)
	}
	var absent map[string]any
	if err := json.Unmarshal(bare, &absent); err != nil {
		t.Fatal(err)
	}
	if _, ok := absent["text"]; ok || !reflect.DeepEqual(got, absent) {
		t.Fatalf("schema changed the rest of the body: %s", raw)
	}
}

func assertResponsesBodyOmitsText(t *testing.T, encode func(Request) ([]byte, error), req Request) {
	raw, err := encode(req)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["text"]; ok {
		t.Fatalf("text key present: %s", raw)
	}
}

func assertFunctionItems(t *testing.T, items []Item) {
	call := items[1]
	if call.Kind != "function_call" || call.CallID != "call_1" || call.Name != "read_file" || call.Arguments != `{"path":"main.go"}` {
		t.Fatal(call)
	}
	item := items[0]
	encoded, err := json.Marshal(item)
	var want, got any
	json.Unmarshal(item.Raw, &want)
	json.Unmarshal(encoded, &got)
	if err != nil || !reflect.DeepEqual(want, got) || !strings.Contains(string(encoded), "opaque") {
		t.Fatalf("reasoning changed: %s", encoded)
	}
}
