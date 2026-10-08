package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func jsonValue(t *testing.T, data []byte) any {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestEncodeMessagesRequest(t *testing.T) {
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
	for _, effort := range []string{"high", ""} {
		t.Run("effort="+effort, func(t *testing.T) {
			req.Effort = effort
			got, err := Options(nil).Encode(req)
			if err != nil {
				t.Fatal(err)
			}
			want := jsonValue(t, golden).(map[string]any)
			if effort == "" {
				delete(want, "output_config")
			}
			if !reflect.DeepEqual(jsonValue(t, got), want) {
				t.Fatalf("request differs from golden (effort=%q):\n%s", effort, got)
			}
		})
	}
	t.Run("empty instructions", func(t *testing.T) {
		req.Instructions = ""
		req.Effort = "high"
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

func TestEncodeArguments(t *testing.T) {
	for _, arguments := range []string{"", "null", "[]", `"text"`, "1", "true", `{"path":`, `{"path":"a"} trailing`} {
		t.Run(arguments, func(t *testing.T) {
			got, err := Options(nil).Encode(codex.Request{Items: []codex.Item{{Kind: "function_call", CallID: "c", Name: "run", Arguments: arguments}}})
			if err != nil {
				t.Fatal(err)
			}
			body := jsonValue(t, got).(map[string]any)
			messages := body["messages"].([]any)
			block := messages[0].(map[string]any)["content"].([]any)[0].(map[string]any)
			if !reflect.DeepEqual(block["input"], map[string]any{}) {
				t.Fatalf("invalid arguments became %v, want {}", block["input"])
			}
		})
	}
}

func TestEncodeInvalidItems(t *testing.T) {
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

func TestClaudeBodyOmitsOutputSchema(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","additionalProperties":false,"required":["notes"],"properties":{"notes":{"type":["array","null"],"items":{"type":"string"}}}}`)
	req := codex.Request{
		Model: "claude-opus-4-6", Effort: "high", Instructions: "Implement the task.",
		Items:        []codex.Item{{Kind: "message", Role: "user", Text: "summarize"}},
		OutputSchema: schema,
	}
	with, err := Options(nil).Encode(req)
	if err != nil {
		t.Fatal(err)
	}
	req.OutputSchema = nil
	without, err := Options(nil).Encode(req)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(with, without) || bytes.Contains(with, []byte("json_schema")) || bytes.Contains(with, schema) {
		t.Fatalf("OutputSchema changed Claude body: %s", with)
	}
}

func TestEncodeEmptyRequest(t *testing.T) {
	encoded, err := Options(nil).Encode(codex.Request{})
	if err != nil {
		t.Fatal(err)
	}
	body := jsonValue(t, encoded).(map[string]any)
	for _, key := range []string{"messages", "tools"} {
		if !reflect.DeepEqual(body[key], []any{}) {
			t.Fatalf("%s = %v, want []", key, body[key])
		}
	}
	if _, ok := body["output_config"]; ok {
		t.Fatal("empty effort must omit output_config")
	}
}
