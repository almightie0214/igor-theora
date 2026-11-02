package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCompletionsProtocol(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"RequestBody", checkCompletionsRequestBody},
		{"BodyOptions", checkCompletionsBodyOptions},
		{"RefreshOutputLimit", func(t *testing.T) { checkRefreshOutputLimit(t, completionsBody, "max_tokens") }},
		{"UnsupportedItems", checkCompletionsUnsupportedItems},
		{"DecodeStream", checkCompletionsDecodeStream},
		{"ServedModels", checkCompletionsServedModels},
		{"FinishReasons", checkCompletionsFinishReasons},
		{"BrokenStreams", checkCompletionsBrokenStreams},
		{"DecodeErrors", checkCompletionsDecodeErrors},
		{"ObserverFailure", checkCompletionsObserverFailure},
		{"BrokenRetries", checkCompletionsBrokenRetries},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

const completionDone = "data: [DONE]\n\n"

const completionOKStream = "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\n" + completionDone

func completionAuth() *Auth {
	return &Auth{Provider: "hive", APIKey: "hive-test-key"}
}

func completionClient(t *testing.T, handler http.HandlerFunc) *Client {
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := NewClient(completionAuth(), Options{URL: server.URL, Encode: completionsBody,
		Decode: decodeCompletions, Headers: func(string) map[string]string { return map[string]string{} }})
	client.opts.Logger = slog.New(slog.NewJSONHandler(io.Discard, nil))
	return client
}

func completionJSONFrame(t *testing.T, value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return "data: " + string(raw) + "\n\n"
}

func completionDeltaFrame(t *testing.T, delta map[string]any, finish ...string) string {
	choice := map[string]any{"delta": delta}
	if len(finish) > 0 {
		choice["finish_reason"] = finish[0]
	}
	return completionJSONFrame(t, map[string]any{"choices": []any{choice}})
}

func completionWire(t *testing.T, req Request) map[string]any {
	var body map[string]any
	client := completionClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("request body is not JSON: %s", raw)
		}
		fmt.Fprint(w, completionOKStream)
	})
	if _, err := client.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	return body
}

func checkCompletionsRequestBody(t *testing.T) {
	req := Request{Provider: "hive", Model: "zai-org/glm-5.3-flash", Effort: "high", Instructions: "rules",
		RunID: "g/t/a1/implement", CacheTTL: "1h", ServiceTier: "priority",
		Items: []Item{
			{Kind: "message", Role: "user", Text: "look", Images: []Image{{Mime: "image/png", Data: []byte{1, 2, 3}}}},
			{Kind: "message", Role: "assistant", Text: "one "},
			{Kind: "message", Role: "assistant", Text: "two"},
			{Kind: "function_call", CallID: "call-a", Name: "read", Arguments: `{"path":"a"}`},
			{Kind: "function_call", CallID: "call-b", Name: "read", Arguments: `{"path":`},
			{Kind: "function_call_output", CallID: "call-a", Output: "A"},
			{Kind: "message", Role: "user", Text: "note"},
			{Kind: "function_call_output", CallID: "call-b", Output: "B"},
			{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","encrypted_content":"opaque"}`)},
		},
		Tools:        []ToolSpec{{Name: "read", Description: "read a file", Parameters: json.RawMessage(`{"type":"object"}`)}},
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"notes":{"type":"string"}}}`),
	}
	const expected = `{
		"model":"zai-org/glm-5.3-flash","stream":true,"stream_options":{"include_usage":true},
		"messages":[
			{"role":"system","content":"rules"},
			{"role":"user","content":[{"type":"text","text":"look"},
				{"type":"image_url","image_url":{"url":"data:image/png;base64,AQID"}}]},
			{"role":"assistant","content":"one two","tool_calls":[
				{"id":"call-a","type":"function","function":{"name":"read","arguments":"{\"path\":\"a\"}"}},
				{"id":"call-b","type":"function","function":{"name":"read","arguments":"{\"invalid_arguments\":\"{\\\"path\\\":\"}"}}]},
			{"role":"tool","tool_call_id":"call-a","content":"A"},
			{"role":"tool","tool_call_id":"call-b","content":"B"},
			{"role":"user","content":"note"}
		],
		"tools":[{"type":"function","function":{"name":"read","description":"read a file","parameters":{"type":"object"}}}],
		"tool_choice":"auto","parallel_tool_calls":true,"reasoning_effort":"high",
		"response_format":{"type":"json_schema","json_schema":{"name":"output","strict":true,
			"schema":{"type":"object","properties":{"notes":{"type":"string"}}}}}
	}`
	var want any
	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		t.Fatal(err)
	}
	if got := completionWire(t, req); !reflect.DeepEqual(got, want) {
		t.Fatalf("body = %#v", got)
	}
	// Valid JSON that is not an object is still not an arguments object.
	const nonObject = `{"model":"m","stream":true,"stream_options":{"include_usage":true},
		"messages":[{"role":"assistant","tool_calls":[
			{"id":"call-c","type":"function","function":{"name":"read","arguments":"{\"invalid_arguments\":\"[\\\"a\\\"]\"}"}}]}]}`
	var wantNonObject any
	if err := json.Unmarshal([]byte(nonObject), &wantNonObject); err != nil {
		t.Fatal(err)
	}
	gotNonObject := completionWire(t, Request{Model: "m",
		Items: []Item{{Kind: "function_call", CallID: "call-c", Name: "read", Arguments: `["a"]`}}})
	if !reflect.DeepEqual(gotNonObject, wantNonObject) {
		t.Fatalf("non-object arguments body = %#v", gotNonObject)
	}
}

func checkCompletionsBodyOptions(t *testing.T) {
	bare := completionWire(t, Request{Model: "m"})
	for _, key := range []string{"tools", "tool_choice", "parallel_tool_calls", "reasoning_effort", "response_format"} {
		if value, ok := bare[key]; ok {
			t.Fatalf("%s must be absent without a reason: %#v", key, value)
		}
	}
	for _, key := range []string{"prompt_cache_key", "service_tier", "include"} {
		if value, ok := bare[key]; ok {
			t.Fatalf("%s must not be sent: %#v", key, value)
		}
	}
	effort := completionWire(t, Request{Model: "m", Effort: "high"})
	if effort["reasoning_effort"] != "high" {
		t.Fatalf("reasoning_effort = %#v", effort["reasoning_effort"])
	}
	tools := completionWire(t, Request{Model: "m", Tools: []ToolSpec{{Name: "read", Parameters: json.RawMessage(`{"type":"object"}`)}}})
	if tools["tool_choice"] != "auto" || tools["parallel_tool_calls"] != true {
		t.Fatalf("tools without choice: %#v", tools)
	}
	schema := completionWire(t, Request{Model: "m", OutputSchema: json.RawMessage(`{"type":"object","required":["notes"]}`)})
	want := map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "output", "strict": true,
		"schema": map[string]any{"type": "object", "required": []any{"notes"}}}}
	if !reflect.DeepEqual(schema["response_format"], want) {
		t.Fatalf("response_format = %#v", schema["response_format"])
	}
}

func checkCompletionsUnsupportedItems(t *testing.T) {
	for _, item := range []Item{
		{Kind: "message", Role: "system", Text: "rules"},
		{Kind: "image", Role: "user"},
	} {
		if _, err := completionsBody(Request{Model: "m", Items: []Item{item}}); err == nil ||
			!strings.Contains(err.Error(), "unsupported") {
			t.Fatalf("item %+v error %v", item, err)
		}
	}
}

func checkCompletionsDecodeStream(t *testing.T) {
	// Index 1 arrives first; final Items must still be in tool index order.
	stream := completionDeltaFrame(t, map[string]any{"tool_calls": []any{
		map[string]any{"index": 1, "id": "call-b", "function": map[string]string{"name": "write"}}}}) +
		completionDeltaFrame(t, map[string]any{"reasoning_content": "think"}) +
		completionDeltaFrame(t, map[string]any{"content": "Hel", "tool_calls": []any{
			map[string]any{"index": 0, "id": "call-a", "function": map[string]string{"name": "read", "arguments": `{"pa`}}}}) +
		completionDeltaFrame(t, map[string]any{"reasoning": "more"}) +
		completionDeltaFrame(t, map[string]any{"content": "lo", "tool_calls": []any{
			map[string]any{"index": 0, "function": map[string]string{"arguments": `th":"a"}`}}}}) +
		completionDeltaFrame(t, map[string]any{}, "tool_calls") +
		completionJSONFrame(t, map[string]any{"usage": map[string]any{"prompt_tokens": 9, "completion_tokens": 4,
			"prompt_tokens_details": map[string]int{"cached_tokens": 2}}}) + completionDone
	var events []StreamEvent
	client := completionClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, stream) })
	got, err := client.Complete(context.Background(), Request{Model: "m", Observer: func(event StreamEvent) error {
		if event.Op == "append" {
			events = append(events, event)
		}
		return nil
	}})
	want := []Item{{Kind: "message", Role: "assistant", Text: "Hello"},
		{Kind: "function_call", CallID: "call-a", Name: "read", Arguments: `{"path":"a"}`},
		{Kind: "function_call", CallID: "call-b", Name: "write", Arguments: "{}"}}
	if err != nil || got.Status != "completed" || !reflect.DeepEqual(got.Items, want) || !reflect.DeepEqual(got.Usage, Usage{Input: 9, Output: 4, CachedInput: 2, Known: UsageKnown{Input: true, Output: true, CachedInput: true}}) {
		t.Fatalf("response %+v error %v", got, err)
	}
	if len(events) != 6 || events[0].Target != (TargetAccount{Provider: "hive", Model: "m", Account: ""}) {
		t.Fatalf("events %+v", events)
	}
	target := events[0].Target
	call := func(arguments string) StreamEvent {
		return StreamEvent{Op: "append", Kind: "arguments", Text: arguments, Item: 2,
			ItemID: "call-a", CallID: "call-a", Name: "read", Target: target}
	}
	wantEvents := []StreamEvent{
		{Op: "append", Kind: "summary", Text: "think", Target: target},
		{Op: "append", Kind: "text", Item: 1, Text: "Hel", Target: target},
		call(`{"pa`),
		{Op: "append", Kind: "summary", Text: "more", Target: target},
		{Op: "append", Kind: "text", Item: 1, Text: "lo", Target: target},
		call(`th":"a"}`),
	}
	if !reflect.DeepEqual(events, wantEvents) {
		t.Fatalf("events %+v", events)
	}
}

func checkCompletionsServedModels(t *testing.T) {
	stream := completionJSONFrame(t, map[string]any{"model": "A", "choices": []any{
		map[string]any{"delta": map[string]string{"content": "ok"}}}}) +
		completionJSONFrame(t, map[string]any{"model": "A"}) +
		completionJSONFrame(t, map[string]any{"model": 42}) +
		completionJSONFrame(t, map[string]any{"model": "B", "usage": map[string]int{"prompt_tokens": 9}}) +
		completionJSONFrame(t, map[string]any{"model": "", "choices": []any{
			map[string]any{"delta": map[string]string{}, "finish_reason": "stop"}}}) +
		completionJSONFrame(t, map[string]any{"model": "B"}) + completionDone
	client := completionClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, stream) })
	got, err := client.Complete(context.Background(), Request{Model: "A"})
	if err != nil || got.Status != "completed" || !reflect.DeepEqual(got.Served, []string{"A", "B"}) ||
		got.Usage.Input != 9 || len(got.Items) != 1 || got.Items[0].Text != "ok" {
		t.Fatalf("response %+v error %v", got, err)
	}
}

func checkCompletionsFinishReasons(t *testing.T) {
	for _, tc := range []struct{ reason, status, message string }{
		{"stop", "completed", ""},
		{"tool_calls", "completed", ""},
		{"length", "incomplete", ""},
		{"content_filter", "failed", "content_filter"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			stream := completionDeltaFrame(t, map[string]any{"content": "x"}, tc.reason) + completionDone
			client := completionClient(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, stream) })
			got, err := client.Complete(context.Background(), Request{Model: "m"})
			if err != nil || got.Status != tc.status || got.Error != tc.message {
				t.Fatalf("response %+v error %v", got, err)
			}
		})
	}
}

func checkCompletionsBrokenStreams(t *testing.T) {
	for _, tc := range []struct{ name, stream, cause string }{
		{"done without finish reason", completionDeltaFrame(t, map[string]any{"content": "partial"}) + completionDone,
			"stream ended without finish_reason"},
		{"eof only", completionDeltaFrame(t, map[string]any{"content": "partial"}),
			"without a terminal event"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeCompletions(strings.NewReader(tc.stream), nil)
			if !errors.Is(err, ErrStreamBroken) || !strings.Contains(err.Error(), tc.cause) {
				t.Fatalf("response %+v error %v", got, err)
			}
		})
	}
}

func checkCompletionsDecodeErrors(t *testing.T) {
	t.Run("error chunk", func(t *testing.T) {
		chunk := completionJSONFrame(t, map[string]any{"model": "reported", "error": map[string]string{"code": "content_policy", "message": "denied"}})
		client := completionClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Model-Signal", "reported-header")
			fmt.Fprint(w, chunk)
		})
		got, err := client.Complete(context.Background(), Request{Model: "m"})
		if err != nil || got.Status != "failed" || got.Error != "denied" || got.ErrorCode != "content_policy" ||
			!reflect.DeepEqual(got.Served, []string{"reported"}) ||
			!reflect.DeepEqual(got.ModelHeaders, map[string][]string{"X-Model-Signal": {"reported-header"}}) {
			t.Fatalf("response %+v error %v", got, err)
		}
	})
	t.Run("invalid JSON", func(t *testing.T) {
		calls := 0
		client := completionClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			fmt.Fprint(w, "data: {\"choices\":\n\n")
		})
		_, err := client.Complete(context.Background(), Request{Model: "m"})
		var rejected *ErrProviderRejected
		if calls != 1 || !errors.Is(err, ErrProviderUnavailable) || errors.As(err, &rejected) ||
			!strings.Contains(err.Error(), "invalid Chat Completions chunk JSON") {
			t.Fatalf("calls %d error %v", calls, err)
		}
	})
}

func checkCompletionsObserverFailure(t *testing.T) {
	cause := errors.New("sink closed")
	calls := 0
	client := completionClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, completionDeltaFrame(t, map[string]any{"content": "x"}))
	})
	got, err := client.Complete(context.Background(), Request{Model: "m", Observer: func(event StreamEvent) error {
		if event.Op == "append" {
			return cause
		}
		return nil
	}})
	var delivery *ErrStreamObserver
	if calls != 1 || !reflect.DeepEqual(got, Response{}) || !errors.As(err, &delivery) ||
		delivery.Cause != cause || errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("calls %d response %+v error %v", calls, got, err)
	}
}

func checkCompletionsBrokenRetries(t *testing.T) {
	partial := completionJSONFrame(t, map[string]any{"model": "partial-model", "choices": []any{
		map[string]any{"delta": map[string]string{"content": "partial"}}}})
	t.Run("second response", func(t *testing.T) {
		var bodies [][]byte
		client := completionClient(t, func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			bodies = append(bodies, body)
			if len(bodies) == 1 {
				w.Header().Set("OpenAI-Model", "partial-header")
				fmt.Fprint(w, partial)
				return
			}
			w.Header().Set("OpenAI-Model", "final-header")
			fmt.Fprint(w, completionJSONFrame(t, map[string]any{"model": "final-model", "choices": []any{
				map[string]any{"delta": map[string]string{"content": "ok"}, "finish_reason": "stop"}}})+completionDone)
		})
		var waits []time.Duration
		client.opts.Wait = func(_ context.Context, delay time.Duration) error {
			waits = append(waits, delay)
			return nil
		}
		got, err := client.Complete(context.Background(), Request{Model: "m",
			Items: []Item{{Kind: "message", Role: "user", Text: "same"}}})
		want := []Item{{Kind: "message", Role: "assistant", Text: "ok"}}
		if err != nil || got.Status != "completed" || !reflect.DeepEqual(got.Items, want) ||
			!reflect.DeepEqual(got.Served, []string{"final-model"}) ||
			!reflect.DeepEqual(got.ModelHeaders, map[string][]string{"Openai-Model": {"final-header"}}) {
			t.Fatalf("response %+v error %v", got, err)
		}
		if len(bodies) != 2 || !reflect.DeepEqual(bodies[0], bodies[1]) {
			t.Fatalf("retry changed the body: %q", bodies)
		}
		if !reflect.DeepEqual(waits, []time.Duration{2 * time.Second}) {
			t.Fatalf("waits %v", waits)
		}
	})
	t.Run("refresh partial", func(t *testing.T) {
		calls := 0
		client := completionClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.Header().Set("OpenAI-Model", "partial-header")
			fmt.Fprint(w, partial)
		})
		got, err := client.Complete(context.Background(), Request{Model: "m", Refresh: true})
		if calls != 1 || !errors.Is(err, ErrStreamBroken) || !reflect.DeepEqual(got.Served, []string{"partial-model"}) ||
			!reflect.DeepEqual(got.ModelHeaders, map[string][]string{"Openai-Model": {"partial-header"}}) {
			t.Fatalf("calls %d response %+v error %v", calls, got, err)
		}
	})
	t.Run("retry limit", func(t *testing.T) {
		calls := 0
		client := completionClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			fmt.Fprint(w, partial)
		})
		var waits []time.Duration
		client.opts.Wait = func(_ context.Context, delay time.Duration) error {
			waits = append(waits, delay)
			return nil
		}
		got, err := client.Complete(context.Background(), Request{Model: "m"})
		var rejected *ErrProviderRejected
		if calls != 6 || !reflect.DeepEqual(got, Response{}) || !errors.Is(err, ErrProviderUnavailable) ||
			errors.Is(err, ErrStreamBroken) || errors.As(err, &rejected) {
			t.Fatalf("calls %d response %+v error %v", calls, got, err)
		}
		if len(waits) != 5 {
			t.Fatalf("waits %v", waits)
		}
	})
}
