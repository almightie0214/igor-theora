package studio

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestM10T01RawArrayGuards(t *testing.T) {
	var item codexItem
	good := json.RawMessage(`{"id":"m1","type":"message","content":[{"type":"output_text","text":"answer"}]}`)
	if err := json.Unmarshal(good, &item); err != nil {
		t.Fatal(err)
	}
	content := terminalObject(good)["content"]
	for _, raw := range []json.RawMessage{nil, json.RawMessage(`null`), json.RawMessage(`[]`), json.RawMessage(`{}`), json.RawMessage(`[`)} {
		if compareTerminalText(item, item, raw, content, 0) == nil || compareTerminalText(item, item, content, raw, 0) == nil {
			t.Fatal("invalid content array accepted")
		}
		state := codexDecodeState{items: []codexItem{item}, itemRaw: []json.RawMessage{good}}
		event := codexEvent{Response: codexResponse{Output: []codexItem{item}}}
		if state.checkCompletedOutput(event, raw) == nil {
			t.Fatal("invalid output array accepted")
		}
	}
	if compareTerminalText(item, item, content, content, 0) != nil {
		t.Fatal("valid content rejected")
	}
	if (&codexDecodeState{}).checkCompletedOutput(codexEvent{}, json.RawMessage(`{}`)) == nil {
		t.Fatal("invalid empty output accepted")
	}
}

func TestM10T01RejectsCaseAliasedTerminalKeys(t *testing.T) {
	for _, tc := range []struct {
		name, old, replacement string
		last                   bool
	}{
		{"done-content", `"content":`, `"CONTENT":`, false},
		{"aggregate-content", `"content":`, `"CONTENT":`, true},
		{"output", `"output":`, `"OUTPUT":`, true},
		{"response-status", `"status":"completed","output"`, `"STATUS":"failed","output"`, true},
		{"done-status", `"status":"completed"`, `"STATUS":"completed"`, false},
		{"aggregate-text", `"text":"the answer"`, `"TEXT":"the answer"`, true},
		{"case-collision", `"content":`, `"CONTENT":[],"content":`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("decoder panicked: %v", p)
				}
			}()
			raw := codecStream()
			index := strings.Index(raw, tc.old)
			if tc.last {
				index = strings.LastIndex(raw, tc.old)
			}
			if index < 0 {
				t.Fatal("fixture target missing")
			}
			raw = raw[:index] + strings.Replace(raw[index:], tc.old, tc.replacement, 1)
			out, err := DecodeCodexInvocation(codecRequest(), []byte(raw))
			if err == nil || len(out.Events) != 0 || out.Result.Terminal.Effect != "" {
				t.Fatal("malformed keys became successful output", err)
			}
		})
	}
}
