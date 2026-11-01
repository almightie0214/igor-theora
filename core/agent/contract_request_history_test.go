package agent

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequestHistory(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"RequestRefsRoundTrip", checkRequestRefsRoundTrip},
		{"BuildRequestRefsRejectsInvalidItems", checkBuildRequestRefsRejectsInvalidItems},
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
			s.Prior, s.RoundMessage = &r.Conversation, "# Restart\nContinue"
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
