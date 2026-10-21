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
		{"EncodeCacheTTL", checkEncodeCacheTTL},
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
		{"text", codex.Response{Status: "completed", Usage: codex.Usage{Input: 60, CachedInput: 20, Output: 7}, Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "Hello world"}}}, false},
		{"tool", codex.Response{Status: "completed", Usage: codex.Usage{Input: 1, Output: 4}, Items: []codex.Item{
			{Kind: "function_call", CallID: "call-1", Name: "read_file", Arguments: `{"path":"README.md"}`},
			{Kind: "function_call", CallID: "call-2", Name: "list_dir", Arguments: `{}`},
		}}, false},
		{"thinking", codex.Response{Status: "completed", Items: []codex.Item{
			{Kind: "reasoning", Raw: json.RawMessage(`{"type":"thinking","thinking":"First think.","signature":"signed-block"}`)},
			{Kind: "reasoning", Raw: json.RawMessage(`{"type":"redacted_thinking","data":"opaque-data"}`)},
		}}, false},
		{"max_tokens", codex.Response{Status: "incomplete", Usage: codex.Usage{Output: 64000}}, false},
		{"error", codex.Response{Status: "failed", Error: "invalid request"}, false},
		{"overloaded", codex.Response{}, true},
		{"api_error", codex.Response{}, true},
		{"unsigned_thinking", codex.Response{Status: "incomplete", Items: []codex.Item{
			{Kind: "reasoning", Raw: json.RawMessage(`{"type":"redacted_thinking","data":"opaque-data"}`)},
			{Kind: "message", Role: "assistant", Text: "Visible answer."},
		}}, false},
		{"truncated", codex.Response{Status: "completed", Usage: codex.Usage{Output: 2}, Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "unfinished"}}}, true},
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
	for _, items := range [][]codex.Item{
		{packet},
		append([]codex.Item{packet}, suffix...),
		append([]codex.Item{packet, {Kind: "message", Role: "user", Text: "# Checkpoint\n{}"}}, suffix...),
	} {
		raw, err := encodeRequest(codex.Request{Instructions: "rules", Items: items})
		if err != nil {
			t.Fatal(err)
		}
		body := jsonValue(t, raw).(map[string]any)
		system := body["system"].([]any)
		messages := body["messages"].([]any)
		control := map[string]any{"type": "ephemeral", "ttl": "1h"}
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
		want := 3
		if len(items) == 1 {
			want = 2
		}
		if count+1 != want {
			t.Fatalf("breakpoints = %d; want %d: %s", count+1, want, raw)
		}
	}
}

// Every Messages cache boundary uses the chosen time; empty keeps 1h.
func checkEncodeCacheTTL(t *testing.T) {
	for _, tc := range []struct{ ttl, want string }{
		{"", "1h"}, {"5m", "5m"}, {"1h", "1h"},
	} {
		t.Run(tc.want+"-"+tc.ttl, func(t *testing.T) {
			raw, err := encodeRequest(codex.Request{CacheTTL: tc.ttl, Instructions: "rules", Items: []codex.Item{
				{Kind: "message", Role: "user", Text: "task packet"},
				{Kind: "function_call", CallID: "c", Name: "read_file", Arguments: `{}`},
				{Kind: "function_call_output", CallID: "c", Output: "contents"},
			}})
			if err != nil {
				t.Fatal(err)
			}
			body := jsonValue(t, raw).(map[string]any)
			want := map[string]any{"type": "ephemeral", "ttl": tc.want}
			system := body["system"].([]any)
			if !reflect.DeepEqual(system[1].(map[string]any)["cache_control"], want) {
				t.Fatalf("system boundary: %s", raw)
			}
			found := 0
			for _, msg := range body["messages"].([]any) {
				for _, block := range msg.(map[string]any)["content"].([]any) {
					control := block.(map[string]any)["cache_control"]
					if control == nil {
						continue
					}
					found++
					if !reflect.DeepEqual(control, want) {
						t.Fatalf("boundary %d has %v; want %v: %s", found, control, want, raw)
					}
				}
			}
			// The packet block and the last block both carry the boundary.
			if found != 2 {
				t.Fatalf("boundaries = %d; want 2: %s", found, raw)
			}
		})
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
