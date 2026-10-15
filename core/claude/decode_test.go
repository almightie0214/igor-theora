package claude

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestDecodeMessagesFixtures(t *testing.T) {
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

func assertMessageResponse(t *testing.T, got, want codex.Response) {
	if got.Status != want.Status || got.Error != want.Error || got.Usage != want.Usage || len(got.Items) != len(want.Items) {
		t.Fatalf("response = %+v; want %+v", got, want)
	}
	for i := range want.Items {
		if want.Items[i].Raw != nil {
			var actual, expected any
			if err := json.Unmarshal(got.Items[i].Raw, &actual); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(want.Items[i].Raw, &expected); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("Raw = %s; want %s", got.Items[i].Raw, want.Items[i].Raw)
			}
			got.Items[i].Raw, want.Items[i].Raw = nil, nil
		}
		if !reflect.DeepEqual(got.Items[i], want.Items[i]) {
			t.Fatalf("item = %+v; want %+v", got.Items[i], want.Items[i])
		}
	}
}

func TestDecodeMessagesObserverMatches(t *testing.T) {
	for _, name := range []string{"text", "tool", "thinking", "max_tokens", "error", "overloaded", "api_error", "unsigned_thinking", "truncated"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + name + ".sse")
			if err != nil {
				t.Fatal(err)
			}
			want, plainErr := decodeStream(strings.NewReader(string(data)))
			got, observedErr := decodeProgress(strings.NewReader(string(data)), func(codex.StreamEvent) error { return nil })
			if !reflect.DeepEqual(got, want) || errors.Is(observedErr, codex.ErrProviderUnavailable) != errors.Is(plainErr, codex.ErrProviderUnavailable) {
				t.Fatalf("observed %+v / %v plain %+v / %v", got, observedErr, want, plainErr)
			}
		})
	}
	_, err := decodeProgress(strings.NewReader("event: content_block_delta\ndata: {invalid}\n\n"), func(event codex.StreamEvent) error {
		t.Errorf("invalid JSON fragment: %+v", event)
		return nil
	})
	if !errors.Is(err, codex.ErrProviderUnavailable) {
		t.Fatalf("invalid JSON error %v", err)
	}
}

func TestDecodeMessagesUsageAndFailures(t *testing.T) {
	stream := "event: message_start\ndata: {\"message\":{\"usage\":{\"input_tokens\":10,\"cache_read_input_tokens\":20,\"cache_creation_input_tokens\":30,\"output_tokens\":1}}}\n\n" +
		"event: message_delta\ndata: {\"delta\":{\"stop_reason\":\"refusal\"},\"usage\":{\"input_tokens\":2,\"cache_read_input_tokens\":0,\"cache_creation_input_tokens\":3,\"output_tokens\":0}}\n\n" +
		"event: message_stop\ndata: {}\n\n"
	got, err := decodeStream(strings.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	assertMessageResponse(t, got, codex.Response{Status: "failed", Error: "refusal", Usage: codex.Usage{Input: 5}})
	for _, stream := range []string{"", "event: message_start\ndata: {invalid}\n\n", "event: message_delta\ndata: {\"delta\":{\"stop_reason\":\"max_tokens\"}}\n\n"} {
		_, err := decodeStream(strings.NewReader(stream))
		if !errors.Is(err, codex.ErrProviderUnavailable) {
			t.Fatalf("stream %q: %v", stream, err)
		}
	}
}
