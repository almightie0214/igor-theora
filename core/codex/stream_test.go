package codex

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestDecodeStreamFixtures(t *testing.T) {
	for _, tc := range []struct {
		file, status string
		usage        Usage
		count        int
	}{
		{"text", "completed", Usage{21, 2, 8}, 1},
		{"function", "completed", Usage{31, 7, 16}, 2},
		{"failed", "failed", Usage{}, 0},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + tc.file + ".sse")
			if err != nil {
				t.Fatal(err)
			}
			response, err := DecodeStream(strings.NewReader(string(data)))
			if err != nil || response.Status != tc.status || response.Usage != tc.usage || len(response.Items) != tc.count {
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

func TestStreamFramingAndIncomplete(t *testing.T) {
	input := ": ping\r\nevent: ignored\r\ndata: not-json\r\n\r\nevent: response.incomplete\r\ndata: {\"response\":\r\ndata: {\"usage\":{\"output_tokens\":4}}}\r\n\r\n"
	response, err := DecodeStream(strings.NewReader(input))
	if err != nil || response.Status != "incomplete" || response.Usage.Output != 4 {
		t.Fatalf("%+v %v", response, err)
	}
	for _, input := range []string{"", "event: response.completed\ndata: {}", "event: response.completed\ndata: {bad}\n\n"} {
		_, err := DecodeStream(strings.NewReader(input))
		if !errors.Is(err, ErrProviderUnavailable) {
			t.Fatalf("%q: %v", input, err)
		}
	}
}

func TestRedactDoesNotMutateInput(t *testing.T) {
	original := map[string]any{"access_token": "secret-a", "nested": []any{map[string]any{"refresh_token": "secret-r", "message": "secret-a and secret-r"}}, "text": `code=secret-code&other=yes`}
	data, err := json.Marshal(Redact(original))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret-a", "secret-r", "secret-code"} {
		if strings.Contains(string(data), secret) {
			t.Fatal(string(data))
		}
	}
	if original["access_token"] != "secret-a" {
		t.Fatal("mutated input")
	}
}
