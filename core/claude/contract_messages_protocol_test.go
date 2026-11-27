//theora:reads core/claude/testdata/**

package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestMessagesProtocol(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"PromptTooLong", checkPromptTooLong},
		{"EncodeMessagesRequest", checkEncodeMessagesRequest},
		{"DecodeMessagesFixtures", checkDecodeMessagesFixtures},
		{"EncodeInvalidItems", checkEncodeInvalidItems},
		{"EncodeImages", checkEncodeImages},
		{"ClaudePacketCacheBreakpoint", checkClaudePacketCacheBreakpoint},
		{"RefreshBody", checkRefreshBody},
		{"CacheCreationUsage", checkCacheCreationUsage},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkEncodeMessagesRequest(t *testing.T) {
	golden, err := os.ReadFile("testdata/request.json")
	if err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(`{"type":"thinking","thinking":"consider this","signature":"signed","extra":9007199254740993}`)
	lastRaw := json.RawMessage(`{"type":"redacted_thinking","data":"opaque"}`)
	req := codex.Request{
		Model: "claude-opus-4-6", Effort: "high", Instructions: "Implement the task.",
		Items: []codex.Item{
			{Kind: "message", Role: "user", Text: "first"},
			{Kind: "message", Role: "user", Text: "second"},
			{Kind: "reasoning", Raw: raw},
			{Kind: "message", Role: "assistant", Text: "calling"},
			{Kind: "function_call", CallID: "call-1", Name: "read_file", Arguments: `{"path":"a.go","line":9007199254740993}`},
			{Kind: "function_call", CallID: "call-2", Name: "read_file", Arguments: `[1,2]`},
			{Kind: "function_call_output", CallID: "call-1", Output: "file contents"},
			{Kind: "function_call_output", CallID: "call-2", Output: "invalid path"},
			{Kind: "message", Role: "user", Text: "continue"},
			{Kind: "reasoning", Raw: lastRaw},
		},
		Tools: []codex.ToolSpec{{Name: "read_file", Description: "Read a file", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"],"additionalProperties":false}`)}},
	}
	schema := json.RawMessage(`{"type":"object","additionalProperties":false,"required":["open_findings"],"properties":{"open_findings":{"type":["array","null"],"items":{"type":"string"}}}}`)
	format := `{"type":"json_schema","schema":` + string(schema) + `}`
	for _, tc := range []struct {
		name   string
		effort string
		schema json.RawMessage
		output string
	}{
		{"effort", "high", nil, `{"effort":"high"}`},
		{"neither", "", nil, ""},
		{"effort and schema", "high", schema, `{"effort":"high","format":` + format + `}`},
		{"schema", "", schema, `{"format":` + format + `}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req.Effort, req.OutputSchema = tc.effort, tc.schema
			got, err := Options(nil).Encode(req)
			if err != nil {
				t.Fatal(err)
			}
			want := jsonValue(t, golden).(map[string]any)
			want["thinking"].(map[string]any)["block_binding"] = map[string]any{"prefix_mismatch_behavior": "drop_block"}
			if tc.output == "" {
				delete(want, "output_config")
			} else {
				want["output_config"] = jsonValue(t, []byte(tc.output))
			}
			if !reflect.DeepEqual(jsonValue(t, got), want) {
				t.Fatalf("request differs from golden (effort=%q, schema=%t):\n%s", tc.effort, len(tc.schema) > 0, got)
			}
		})
	}
	t.Run("empty instructions", func(t *testing.T) {
		req.Instructions = ""
		req.Effort, req.OutputSchema = "high", nil
		got, err := Options(nil).Encode(req)
		if err != nil {
			t.Fatal(err)
		}
		body := jsonValue(t, got).(map[string]any)
		system := body["system"].([]any)
		if len(system) != 1 {
			t.Fatalf("empty instructions: system has %d blocks, want 1", len(system))
		}
		if _, ok := system[0].(map[string]any)["cache_control"]; ok {
			t.Fatal("empty instructions: system must not have cache_control")
		}
		want := jsonValue(t, golden).(map[string]any)
		want["thinking"].(map[string]any)["block_binding"] = map[string]any{"prefix_mismatch_behavior": "drop_block"}
		want["system"] = want["system"].([]any)[:1]
		if !reflect.DeepEqual(body, want) {
			t.Fatalf("empty instructions request differs from golden:\n%s", got)
		}
	})
	t.Run("tool results before text", testToolResultOrder)
	if string(raw) != `{"type":"thinking","thinking":"consider this","signature":"signed","extra":9007199254740993}` || string(lastRaw) != `{"type":"redacted_thinking","data":"opaque"}` {
		t.Fatal("encoding mutated reasoning Raw")
	}
}

func checkDecodeMessagesFixtures(t *testing.T) {
	cases := []struct {
		name        string
		want        codex.Response
		unavailable bool
	}{
		{"text", codex.Response{Status: "completed", Usage: codex.Usage{Input: 60, CachedInput: 20, Output: 7, Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}, Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "Hello world"}}}, false},
		{"tool", codex.Response{Status: "completed", Usage: codex.Usage{Input: 1, Output: 4, Known: codex.UsageKnown{Output: true}}, Items: []codex.Item{
			{Kind: "function_call", CallID: "call-1", Name: "read_file", Arguments: `{"path":"README.md"}`},
			{Kind: "function_call", CallID: "call-2", Name: "list_dir", Arguments: `{}`},
		}}, false},
		{"thinking", codex.Response{Status: "completed", Items: []codex.Item{
			{Kind: "reasoning", Raw: json.RawMessage(`{"type":"thinking","thinking":"First think.","signature":"signed-block"}`)},
			{Kind: "reasoning", Raw: json.RawMessage(`{"type":"redacted_thinking","data":"opaque-data"}`)},
		}}, false},
		{"max_tokens", codex.Response{Status: "incomplete", Usage: codex.Usage{Output: 64000, Known: codex.UsageKnown{Output: true}}}, false},
		{"error", codex.Response{Status: "failed", Error: "invalid request"}, false},
		{"overloaded", codex.Response{}, true},
		{"api_error", codex.Response{}, true},
		{"unsigned_thinking", codex.Response{Status: "incomplete", Items: []codex.Item{
			{Kind: "reasoning", Raw: json.RawMessage(`{"type":"redacted_thinking","data":"opaque-data"}`)},
			{Kind: "message", Role: "assistant", Text: "Visible answer."},
		}}, false},
		{"truncated", codex.Response{Status: "completed", Usage: codex.Usage{Output: 2, Known: codex.UsageKnown{Output: true}}, Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "unfinished"}}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + tc.name + ".sse")
			if err != nil {
				t.Fatal(err)
			}
			got, err := Options(nil).Decode(strings.NewReader(string(data)), nil)
			if tc.unavailable {
				if !errors.Is(err, codex.ErrProviderUnavailable) {
					t.Fatalf("error = %v", err)
				}
				if strings.Contains(err.Error(), "secret-access-token") {
					t.Fatalf("error contains credentials: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			assertMessageResponse(t, got, tc.want)
			if got.Status == "failed" {
				var request *codex.ErrRequestRejected
				if failure := codex.FailedResponseError(got); !errors.As(failure, &request) || request.Body != "invalid request" {
					t.Fatalf("failed stream: %v", failure)
				}
			}
		})
	}
}

func checkEncodeInvalidItems(t *testing.T) {
	for _, test := range []struct {
		name string
		item codex.Item
		want string
	}{
		{"kind", codex.Item{Kind: "unknown"}, "unsupported request item kind"},
		{"role", codex.Item{Kind: "message", Role: "system"}, "unsupported message role"},
		{"reasoning_json", codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{`)}, "decode reasoning block"},
		{"reasoning_array", codex.Item{Kind: "reasoning", Raw: json.RawMessage(`[]`)}, "decode reasoning block"},
		{"reasoning_null", codex.Item{Kind: "reasoning", Raw: json.RawMessage(`null`)}, "reasoning block must be a JSON object"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := Options(nil).Encode(codex.Request{Items: []codex.Item{test.item}})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
	_, err := Options(nil).Encode(codex.Request{Tools: []codex.ToolSpec{{Parameters: json.RawMessage(`{`)}}})
	if err == nil || !strings.Contains(err.Error(), "marshal Messages request") {
		t.Fatalf("invalid schema: got %v", err)
	}
}

func checkEncodeImages(t *testing.T) {
	t.Parallel()
	data, err := Options(nil).Encode(codex.Request{Model: "claude", Items: []codex.Item{
		{Kind: "message", Role: "user", Text: "look", Images: []codex.Image{
			{Mime: "image/png", Data: []byte{1, 2, 3}},
			{Mime: "image/jpeg", Data: []byte{0, 255}},
		}},
		{Kind: "message", Role: "user", Text: "# Checkpoint\n\nstate"},
		{Kind: "message", Role: "assistant", Text: "answer", Images: []codex.Image{{Mime: "image/png", Data: []byte{1}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	body := jsonValue(t, data).(map[string]any)
	want := jsonValue(t, []byte(`[
		{"role":"user","content":[
			{"type":"text","text":"look"},
			{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AQID"}},
			{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"AP8="},"cache_control":{"type":"ephemeral","ttl":"1h"}},
			{"type":"text","text":"# Checkpoint\n\nstate"}
		]},
		{"role":"assistant","content":[{"type":"text","text":"answer","cache_control":{"type":"ephemeral","ttl":"1h"}}]}
	]`))
	if !reflect.DeepEqual(body["messages"], want) {
		t.Fatalf("messages=%s", data)
	}
}

func checkClaudePacketCacheBreakpoint(t *testing.T) {
	packet := codex.Item{Kind: "message", Role: "user", Text: "task packet"}
	suffix := []codex.Item{
		{Kind: "function_call", CallID: "c", Name: "read_file", Arguments: `{}`},
		{Kind: "function_call_output", CallID: "c", Output: "contents"},
	}
	for _, tc := range []struct {
		items []codex.Item
		ttl   string
	}{
		{[]codex.Item{packet}, ""},
		{append([]codex.Item{packet}, suffix...), ""},
		{append([]codex.Item{packet, {Kind: "message", Role: "user", Text: "# Checkpoint\n{}"}}, suffix...), ""},
		// A chosen time replaces the default at every boundary.
		{append([]codex.Item{packet}, suffix...), "5m"},
	} {
		raw, err := encodeRequest(codex.Request{CacheTTL: tc.ttl, Instructions: "rules", Items: tc.items}, true)
		if err != nil {
			t.Fatal(err)
		}
		body := jsonValue(t, raw).(map[string]any)
		system := body["system"].([]any)
		messages := body["messages"].([]any)
		want := tc.ttl
		if want == "" {
			want = "1h"
		}
		control := map[string]any{"type": "ephemeral", "ttl": want}
		first := messages[0].(map[string]any)["content"].([]any)[0].(map[string]any)
		lastBlocks := messages[len(messages)-1].(map[string]any)["content"].([]any)
		for _, block := range []map[string]any{system[1].(map[string]any), first, lastBlocks[len(lastBlocks)-1].(map[string]any)} {
			if !reflect.DeepEqual(block["cache_control"], control) {
				t.Fatalf("cache boundary missing: %s", raw)
			}
		}
		if first["text"] != packet.Text {
			t.Fatalf("packet changed: %v", first)
		}
		count := 0
		for _, msg := range messages {
			for _, block := range msg.(map[string]any)["content"].([]any) {
				if block.(map[string]any)["cache_control"] != nil {
					count++
				}
			}
		}
		// One system boundary, packet and tail; packet-only has one shared boundary.
		wantCount := 3
		if len(tc.items) == 1 {
			wantCount = 2
		}
		if count+1 != wantCount {
			t.Fatalf("breakpoints = %d; want %d: %s", count+1, wantCount, raw)
		}
	}
}

func jsonValue(t *testing.T, data []byte) any {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func testToolResultOrder(t *testing.T) {
	for _, texts := range [][]string{{"warning"}, {"first warning", "second warning"}} {
		t.Run(strings.Join(texts, ","), func(t *testing.T) {
			items := []codex.Item{
				{Kind: "function_call", CallID: "a", Name: "read_file", Arguments: `{}`},
				{Kind: "function_call", CallID: "b", Name: "read_file", Arguments: `{}`},
				{Kind: "function_call_output", CallID: "a", Output: "output a"},
			}
			for _, text := range texts {
				items = append(items, codex.Item{Kind: "message", Role: "user", Text: text})
			}
			items = append(items, codex.Item{Kind: "function_call_output", CallID: "b", Output: "output b"})
			got, err := Options(nil).Encode(codex.Request{Items: items})
			if err != nil {
				t.Fatal(err)
			}
			body := jsonValue(t, got).(map[string]any)
			messages := body["messages"].([]any)
			wantBlocks := []any{
				map[string]any{"type": "tool_result", "tool_use_id": "a", "content": "output a"},
				map[string]any{"type": "tool_result", "tool_use_id": "b", "content": "output b"},
			}
			for _, text := range texts {
				wantBlocks = append(wantBlocks, map[string]any{"type": "text", "text": text})
			}
			wantBlocks[len(wantBlocks)-1].(map[string]any)["cache_control"] = map[string]any{"type": "ephemeral", "ttl": "1h"}
			want := []any{
				map[string]any{"role": "assistant", "content": []any{
					map[string]any{"type": "tool_use", "id": "a", "name": "read_file", "input": map[string]any{}},
					map[string]any{"type": "tool_use", "id": "b", "name": "read_file", "input": map[string]any{}},
				}},
				map[string]any{"role": "user", "content": wantBlocks},
			}
			if !reflect.DeepEqual(messages, want) {
				t.Fatalf("messages = %v; want %v", messages, want)
			}
		})
	}
}

func checkRefreshBody(t *testing.T) {
	req := codex.Request{
		Model: "claude-opus-4-6", Effort: "high", ServiceTier: "priority", CacheTTL: "5m",
		Instructions: "rules", CacheKey: "cache", RunID: "run",
		OutputSchema: json.RawMessage(`{"type":"object"}`),
		Items: []codex.Item{
			{Kind: "message", Role: "user", Text: "packet"},
			{Kind: "reasoning", Raw: json.RawMessage(`{"type":"thinking","thinking":"plan","signature":"signed"}`)},
			{Kind: "function_call", CallID: "call", Name: "read_file", Arguments: `{"path":"a.go"}`},
			{Kind: "function_call_output", CallID: "call", Output: "contents"},
		},
		Tools: []codex.ToolSpec{{Name: "read_file", Parameters: json.RawMessage(`{"type":"object"}`)}},
	}
	for _, tc := range []struct {
		name   string
		opts   codex.Options
		claude bool
	}{
		{"Messages", Options(nil), true},
		{"Responses", codex.CodexOptions(nil), false},
		{"Completions", codex.HiveOptions(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req.Refresh, req.MaxOutputTokens = false, 0
			if !tc.claude {
				req.MaxOutputTokens = 16
			}
			plain, err := tc.opts.Encode(req)
			if err != nil {
				t.Fatal(err)
			}
			req.Refresh, req.MaxOutputTokens = true, 0
			got, err := tc.opts.Encode(req)
			if err != nil {
				t.Fatal(err)
			}
			want := plain
			if tc.claude {
				want = bytes.Replace(plain, []byte(`"max_tokens":64000`), []byte(`"max_tokens":1`), 1)
				body := jsonValue(t, got).(map[string]any)
				if body["max_tokens"] != json.Number("1") || body["tool_choice"] != nil {
					t.Fatalf("refresh output control = %s", got)
				}
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("refresh body differs:\ngot %s\nwant %s", got, want)
			}
		})
	}
}

func checkCacheCreationUsage(t *testing.T) {
	start := `event: message_start
data: {"message":{"usage":{"input_tokens":10,"cache_read_input_tokens":20,"cache_creation_input_tokens":30,"cache_creation":{"ephemeral_5m_input_tokens":5,"ephemeral_1h_input_tokens":25}}}}

`
	for _, tc := range []struct {
		name, delta string
		want        codex.Usage
	}{
		{"partial update", `{"ephemeral_5m_input_tokens":7}`, codex.Usage{Input: 60, CachedInput: 20, Output: 1, CacheWrite5m: 7, CacheWrite1h: 25}},
		{"explicit zero", `{"ephemeral_1h_input_tokens":0}`, codex.Usage{Input: 60, CachedInput: 20, Output: 1, CacheWrite5m: 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := start + `event: message_delta
data: {"delta":{"stop_reason":"max_tokens"},"usage":{"output_tokens":1,"cache_creation":` + tc.delta + `}}

event: message_stop
data: {}

`
			got, err := Options(nil).Decode(strings.NewReader(stream), nil)
			if err != nil {
				t.Fatal(err)
			}
			tc.want.Known = codex.UsageKnown{Input: true, CachedInput: true, Output: true, CacheWrite5m: true, CacheWrite1h: true}
			assertMessageResponse(t, got, codex.Response{Status: "incomplete", Usage: tc.want})
		})
	}
}

func checkPromptTooLong(t *testing.T) {
	auth := claudeAuth()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, "{\"error\":{\"message\":\"prompt is too long %s\"}}", auth.AccessToken)
	}))
	defer server.Close()
	opts := Options(auth)
	opts.URL = server.URL
	_, err := codex.NewClient(auth, opts).Complete(context.Background(), codex.Request{})
	if !errors.Is(err, codex.ErrContextOverflow) {
		t.Fatal(err)
	}
	if !strings.Contains(err.Error(), "HTTP 400") || !strings.Contains(err.Error(), "prompt is too long [redacted]") || strings.Contains(err.Error(), auth.AccessToken) {
		t.Fatalf("unsafe context error: %v", err)
	}
}
