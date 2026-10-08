package agent

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestCompactRequestsBuildsReferences(t *testing.T) {
	t.Parallel()
	packet := codex.Item{Kind: "message", Role: "user", Text: "packet"}
	thought := codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","value":9007199254740993}`)}
	out := codex.Item{Kind: "function_call_output", CallID: "call", Output: "output"}
	first := codex.Request{Instructions: "contract", Items: []codex.Item{packet}, Tools: []codex.ToolSpec{{Name: "tool", Parameters: json.RawMessage(`{ "type": "object" }`)}}}
	second := first
	second.Items = []codex.Item{packet, thought, out}
	third := second
	third.Instructions = CheckpointInstructions
	third.Tools = nil
	third.Items = []codex.Item{{Kind: "message", Role: "user", Text: "# Checkpoint"}}
	events := []EventRecord{
		requestJSONEvent(t, ModelRequest, first),
		requestJSONEvent(t, ModelResponse, codex.Response{Items: []codex.Item{thought}}),
		requestJSONEvent(t, ToolResult, out),
		requestJSONEvent(t, ModelRequest, second),
		requestJSONEvent(t, ModelRequest, third),
	}
	before := append([]EventRecord(nil), events...)
	payloads, err := CompactRequests(events)
	if err != nil || len(payloads) != 3 {
		t.Fatalf("compact payloads=%d error=%v", len(payloads), err)
	}
	if !reflect.DeepEqual(before, events) {
		t.Fatal("compact changed input events")
	}
	assertCompactedHeaders(t, payloads)
	for i, position := range []int{0, 3, 4} {
		events[position].Payload = string(payloads[i])
	}
	assertRequestRecords(t, events, []codex.Request{first, second, third})
	if again, err := CompactRequests(events); err != nil || again != nil {
		t.Fatalf("already compact: %s, %v", again, err)
	}
	// Mixed-format runs convert as a unit without breaking inherited headers.
	events[0] = before[0]
	if mixed, err := CompactRequests(events); err != nil || len(mixed) != 3 {
		t.Fatalf("mixed run: %s, %v", mixed, err)
	}
}

func assertCompactedHeaders(t *testing.T, payloads []json.RawMessage) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payloads[1], &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["Keep"]) != "1" || fields["Instructions"] != nil || fields["Tools"] != nil || string(fields["Append"]) != `[{"index":0,"response":0},{"tool_result":"call"}]` {
		t.Fatalf("incorrect references: %s", payloads[1])
	}
	if err := json.Unmarshal(payloads[2], &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["Keep"]) != "0" || fields["Instructions"] == nil || string(fields["Tools"]) != "null" || !strings.Contains(string(fields["Append"]), "# Checkpoint") {
		t.Fatalf("checkpoint fields: %s", payloads[2])
	}
}

func TestCompactRequestsRejectsChangedContent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, payload, want string
	}{
		{"parts", `{"Items":[{"type":"message","role":"user","content":[{"type":"input_text","text":"a"},{"type":"input_text","text":"b"}]}]}`, "Items differs"},
		{"unknown field", `{"Items":[],"Extra":"must not disappear"}`, "lacks original field Extra"},
		{"invalid JSON", `{`, "read request format"},
		{"unsupported item", `{"Items":[{"type":"unknown"}]}`, "unsupported request item kind"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := []EventRecord{{Kind: ModelRequest, Payload: tc.payload}}
			before := append([]EventRecord(nil), events...)
			data, err := CompactRequests(events)
			if data != nil || err == nil || !strings.Contains(err.Error(), tc.want) || !reflect.DeepEqual(before, events) {
				t.Fatalf("payload=%s error=%v events changed=%t", data, err, !reflect.DeepEqual(before, events))
			}
		})
	}
	old := []EventRecord{{Kind: ModelRequest, Payload: `{"Items":[]}`}}
	for _, bad := range []EventRecord{
		{Kind: ModelRequest, Payload: `{"Keep":1,"Append":[]}`},
		{Kind: ModelRequest, Payload: `{"Keep":0,"Append":[{"response":0,"index":0}]}`},
		{Kind: ModelResponse, Payload: `{`},
		{Kind: ToolResult, Payload: `{`},
	} {
		if payloads, err := CompactRequests(append(old, bad)); err == nil || payloads != nil {
			t.Fatalf("bad event %s accepted: %s", bad.Payload, payloads)
		}
	}
	if data, err := CompactRequests([]EventRecord{{Kind: "note", Payload: `{`}}); err != nil || data != nil {
		t.Fatalf("run without requests: %s, %v", data, err)
	}
}

func TestCompactRequestsVerifiesAssembledResult(t *testing.T) {
	t.Parallel()
	original := codex.Request{Instructions: "contract", Items: []codex.Item{}}
	events := []EventRecord{requestJSONEvent(t, ModelRequest, original)}
	changed := []EventRecord{{Kind: ModelRequest, Payload: `{"Instructions":"different","Keep":0,"Append":[]}`}}
	if err := verifyCompactRequests(events, changed, []codex.Request{original}); err == nil || !strings.Contains(err.Error(), "differs from original") {
		t.Fatalf("mismatch accepted: %v", err)
	}
}
