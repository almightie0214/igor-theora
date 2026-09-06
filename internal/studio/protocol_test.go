package studio

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestCatalogFailsClosed(t *testing.T) {
	for _, model := range []string{"mock-model", "gpt-4.1", ""} {
		if _, err := ResolveModel("openai", model, nil); err == nil {
			t.Fatalf("accepted %q", model)
		}
	}
	if _, err := ResolveModel("other", "gpt-4.1-2025-04-14", nil); err == nil {
		t.Fatal("provider accepted")
	}
	if _, err := ResolveModel("openai", "gpt-4.1-2025-04-14", []Capability{"tool_call"}); err == nil {
		t.Fatal("unsupported capability accepted")
	}
	spec, err := ResolveModel("openai", "gpt-4.1-2025-04-14", []Capability{Text})
	if err != nil || spec.ContextTokens != 1047576 || spec.MaxOutputTokens != 32768 {
		t.Fatalf("%+v %v", spec, err)
	}
}

func TestChatProtocol(t *testing.T) {
	input := ChatInput{Model: "gpt-4.1-2025-04-14", Messages: []ChatMessage{{Role: "user", Content: "Hello"}}, MaxOutputTokens: 32}
	body, err := EncodeChat(input)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatal(err)
	}
	if wire["stream"] != false || wire["max_completion_tokens"] != float64(32) {
		t.Fatal(string(body))
	}
	data, err := os.ReadFile("testdata/openai-chat.json")
	if err != nil {
		t.Fatal(err)
	}
	output, err := DecodeChat(200, data, input.Model)
	if err != nil || output.Text != "Hello!" || output.Outcome != Completed || output.Usage.TotalTokens != 12 {
		t.Fatalf("%+v %v", output, err)
	}
	for _, body := range []string{`{`, `{}`, `{"choices":[]}`, string(data[:len(data)/2])} {
		if _, err := DecodeChat(200, []byte(body), input.Model); err == nil {
			t.Fatal("malformed success")
		}
	}
	input.MaxOutputTokens = 32769
	if _, err := EncodeChat(input); err == nil {
		t.Fatal("oversized output accepted")
	}
	input.MaxOutputTokens = 32
	input.Messages[0].Role = "tool"
	if _, err := EncodeChat(input); err == nil {
		t.Fatal("unsupported message accepted")
	}
}

func TestChatRejectsInvalidEvidence(t *testing.T) {
	data, err := os.ReadFile("testdata/openai-chat.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{`"total_tokens": 12`, `"total_tokens": 11`},
		{`"prompt_tokens": 9`, `"prompt_tokens": -9`},
		{`"total_tokens": 12`, `"ignored": 12`},
		{`"gpt-4.1-2025-04-14"`, `"other"`},
		{`"content": "Hello!"`, `"content": null`},
		{`"refusal": null`, `"tool_calls": [{"id":"call"}]`},
		{`"refusal": null`, `"function_call": {"name":"tool"}`},
	} {
		body := strings.Replace(string(data), change[0], change[1], 1)
		if _, err := DecodeChat(200, []byte(body), "gpt-4.1-2025-04-14"); err == nil {
			t.Fatalf("accepted %v", change)
		}
	}
}

func TestChatTerminalAndFailures(t *testing.T) {
	data, err := os.ReadFile("testdata/openai-chat.json")
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	choice := wire["choices"].([]any)[0].(map[string]any)
	for reason, want := range map[string]ChatOutcome{"length": OutputLimit, "content_filter": Refused, "tool_calls": ProtocolUnknown, "new_reason": ProtocolUnknown} {
		choice["finish_reason"] = reason
		body, _ := json.Marshal(wire)
		got, err := DecodeChat(200, body, "gpt-4.1-2025-04-14")
		if want == ProtocolUnknown {
			if err == nil {
				t.Fatal("unknown terminal accepted")
			}
			continue
		}
		if err != nil || got.Outcome != want {
			t.Fatalf("%+v %v", got, err)
		}
	}
	for status, want := range map[int]ChatOutcome{400: InvalidRequest, 401: AuthenticationFailed, 403: AuthenticationFailed, 429: RateLimited, 500: ProviderFailure, 408: EffectUnknown} {
		got, err := DecodeChat(status, []byte(`{"error":{"message":"secret"}}`), "gpt-4.1-2025-04-14")
		if err != nil || got.Outcome != want || got.Text != "" {
			t.Fatalf("%+v %v", got, err)
		}
	}
}
