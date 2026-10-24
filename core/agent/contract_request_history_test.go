package agent

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRequestHistory(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"RequestRefsRoundTrip", checkRequestRefsRoundTrip},
		{"BuildRequestRefsRejectsInvalidItems", checkBuildRequestRefsRejectsInvalidItems},
		{"CompactRequestsBuildsReferences", checkCompactRequestsBuildsReferences},
		{"CompactRequestsRejectsChangedContent", checkCompactRequestsRejectsChangedContent},
		{"recorded before loop", checkRequestHistoryRecorded},
		{"invalid recorded event", checkRequestHistoryInvalidRecord},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkRequestHistoryRecorded(t *testing.T) {
	s, p := testSpec(t,
		response(codex.Item{Kind: "message", Role: "assistant", Text: "loop thought"}, call("list_dir", `{"path":"."}`)),
		response(call("submit", `{"summary":"done","tests_run":[]}`)),
	)
	prior := codex.Request{Instructions: CheckpointInstructions, Items: []codex.Item{{Kind: "message", Role: "user", Text: "summary input"}}}
	payload, err := BuildRequestRefs(nil, nil, nil, prior)
	if err != nil {
		t.Fatal(err)
	}
	s.Recorded = []EventRecord{
		{Kind: Note, Payload: `{`},
		{Kind: ModelRequest, Payload: string(payload)},
		requestJSONEvent(t, ModelResponse, response(
			codex.Item{Kind: "message", Role: "assistant", Text: "summary thought"},
			codex.Item{Kind: "message", Role: "assistant", Text: "summary output"},
		)),
	}
	events := captureRequestEvents(&s)
	*events = append(*events, s.Recorded...)
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	assertRequestRecords(t, *events, append([]codex.Request{prior}, p.requests...))
}

func checkRequestHistoryInvalidRecord(t *testing.T) {
	for _, kind := range []string{ModelResponse, ToolResult} {
		t.Run(kind, func(t *testing.T) {
			s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`)))
			s.Recorded = []EventRecord{{Kind: kind, Payload: `{`}}
			_, err := Run(context.Background(), s)
			assertFailure(t, err, "internal_error")
			if len(p.requests) != 0 {
				t.Fatal("sent a request after invalid stored event")
			}
		})
	}
}

func checkRequestRefsRoundTrip(t *testing.T) {
	t.Parallel()
	t.Run("parallel calls and full output", func(t *testing.T) {
		s, p := testSpec(t,
			response(codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","encrypted_content":"opaque"}`)}, call("read_file", `{"path":"large"}`), call("list_dir", `{"path":"."}`)),
			response(call("list_dir", `{"path":"./"}`)),
			response(call("submit", `{"summary":"done","tests_run":[]}`)),
		)
		if err := os.WriteFile(filepath.Join(s.Worktree, "large"), []byte(strings.Repeat("output", 2000)), 0600); err != nil {
			t.Fatal(err)
		}
		events := captureRequestEvents(&s)
		r, err := Run(context.Background(), s)
		if err != nil {
			t.Fatal(err)
		}
		payloads := assertRequestRecords(t, *events, p.requests)
		added := requestAppend(t, payloads[1])
		if len(added) != 5 || string(added[0]["response"]) != "0" || string(added[1]["index"]) != "1" || string(added[2]["index"]) != "2" || string(added[3]["tool_result"]) != `"read_file"` || string(added[4]["tool_result"]) != `"list_dir"` {
			t.Fatalf("parallel append=%s", payloads[1]["Append"])
		}
		if string(payloads[1]["Keep"]) != "1" || string(payloads[2]["Keep"]) != "6" {
			t.Fatalf("prefix not kept: %s %s", payloads[1]["Keep"], payloads[2]["Keep"])
		}
		t.Run("continued run starts inline", func(t *testing.T) {
			s.Provider = &queuedProvider{responses: []codex.Response{response(call("submit", `{"summary":"continued","tests_run":[]}`))}}
			s.Prior, s.Continued, s.RoundMessage = &r.Conversation, true, "# Restart\nContinue"
			s.Limits.MaxTotalTokens, s.Limits.MaxRunDuration = 100000, time.Minute
			events := captureRequestEvents(&s)
			if _, err := Run(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			payloads := assertRequestRecords(t, *events, s.Provider.(*queuedProvider).requests)
			if string(payloads[0]["Keep"]) != "0" {
				t.Fatal("continued first request kept previous-run items")
			}
			for _, ref := range requestAppend(t, payloads[0]) {
				if len(ref) != 1 || ref["item"] == nil {
					t.Fatalf("previous-run reference: %v", ref)
				}
			}
		})
	})
	t.Run("checkpoint after compaction", testRequestRefsCheckpoint)
}

func checkBuildRequestRefsRejectsInvalidItems(t *testing.T) {
	t.Parallel()
	bad := codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{`)}
	for _, tc := range []struct {
		previous  *codex.Request
		responses [][]codex.Item
		req       codex.Request
	}{
		{req: codex.Request{Items: []codex.Item{bad}}},
		{previous: &codex.Request{Items: []codex.Item{bad}}},
		{responses: [][]codex.Item{{bad}}},
	} {
		if _, err := BuildRequestRefs(tc.previous, tc.responses, nil, tc.req); err == nil {
			t.Fatal("invalid JSON accepted")
		}
	}
}

func checkCompactRequestsBuildsReferences(t *testing.T) {
	t.Parallel()
	packet := codex.Item{Kind: "message", Role: "user", Text: "packet"}
	thought := codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","value":9007199254740993}`)}
	out := codex.Item{Kind: "function_call_output", CallID: "call", Output: "output"}
	first := codex.Request{Instructions: "contract", Items: []codex.Item{packet}, Tools: []codex.ToolSpec{{Name: "tool", Parameters: json.RawMessage(`{ "type": "object" }`)}}}
	second := first
	second.Items = []codex.Item{packet, thought, out}
	third := second
	third.Instructions = CheckpointInstructions
	third.OutputSchema = json.RawMessage(checkpointOutputSchema)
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
	events[0] = before[0]
	if mixed, err := CompactRequests(events); err != nil || len(mixed) != 3 {
		t.Fatalf("mixed run: %s, %v", mixed, err)
	}
}

func checkCompactRequestsRejectsChangedContent(t *testing.T) {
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

func testRequestRefsCheckpoint(t *testing.T) {
	first := response(call("list_dir", `{"path":"."}`))
	// A positive first measure makes the next request exceed the target's start line.
	first.Usage.Input, first.Usage.CachedInput = 20000, 20000
	s, p := compactionSpec(t, 20000, 20000, first, deltaResponse(`{"notes":["remember"]}`), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.Prior.CharsPerToken = 0
	events := captureRequestEvents(&s)
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	payloads := assertRequestRecords(t, *events, p.requests)
	if len(payloads) != 4 || p.requests[2].Instructions != CheckpointInstructions {
		t.Fatalf("requests=%d; missing summary request", len(payloads))
	}
	if string(payloads[3]["Keep"]) != "0" || len(p.requests[3].Items) >= len(p.requests[0].Items)+2 {
		t.Fatal("compaction did not reduce prefix/conversation")
	}
	for _, ref := range requestAppend(t, payloads[3]) {
		if strings.Contains(string(ref["item"]), "# Checkpoint") {
			return
		}
	}
	t.Fatal("checkpoint not inline")
}

func requestAppend(t *testing.T, fields map[string]json.RawMessage) []map[string]json.RawMessage {
	var added []map[string]json.RawMessage
	if err := json.Unmarshal(fields["Append"], &added); err != nil {
		t.Fatal(err)
	}
	return added
}

func requestJSONEvent(t *testing.T, kind string, value any) EventRecord {
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return EventRecord{Kind: kind, Payload: string(data)}
}
