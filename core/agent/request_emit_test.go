package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func captureRequestEvents(s *Spec) *[]EventRecord {
	events := new([]EventRecord)
	s.Sink = func(kind string, data json.RawMessage) error {
		*events = append(*events, EventRecord{Kind: kind, Payload: string(data)})
		return nil
	}
	return events
}

func assertRequestRecords(t *testing.T, events []EventRecord, sent []codex.Request) []map[string]json.RawMessage {
	requests, err := AssembleRequests(events)
	if err != nil || len(requests) != len(sent) {
		t.Fatalf("assembled=%d sent=%d error=%v", len(requests), len(sent), err)
	}
	var payloads []map[string]json.RawMessage
	for _, event := range events {
		if event.Kind != ModelRequest {
			continue
		}
		i := len(payloads)
		actual, err := json.Marshal(sent[i])
		if err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(requests[i])
		if err != nil || !bytes.Equal(actual, got) {
			t.Fatalf("request %d round trip differs: error=%v", i, err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(event.Payload), &fields); err != nil {
			t.Fatal(err)
		}
		if fields["Items"] != nil || fields["Keep"] == nil || fields["Append"] == nil {
			t.Fatalf("request %d not reference format: %s", i, event.Payload)
		}
		for _, key := range []string{"Instructions", "Tools"} {
			changed := i == 0
			if i > 0 {
				old, _, _ := requestFields(sent[i-1])
				next, _, _ := requestFields(sent[i])
				changed = !bytes.Equal(old[key], next[key])
			}
			if (fields[key] != nil) != changed {
				t.Fatalf("request %d header %s change=%t, payload=%s", i, key, changed, event.Payload)
			}
		}
		payloads = append(payloads, fields)
	}
	return payloads
}

func requestAppend(t *testing.T, fields map[string]json.RawMessage) []map[string]json.RawMessage {
	var added []map[string]json.RawMessage
	if err := json.Unmarshal(fields["Append"], &added); err != nil {
		t.Fatal(err)
	}
	return added
}

func TestRequestRefsRoundTrip(t *testing.T) {
	t.Parallel()
	t.Run("parallel calls and inline stub", func(t *testing.T) {
		s, p := testSpec(t,
			response(codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","encrypted_content":"opaque"}`)}, call("read_file", `{"path":"large"}`), call("list_dir", `{"path":"."}`)),
			response(call("list_dir", `{"path":"./"}`)),
			response(call("submit", `{"summary":"done","tests_run":[]}`)),
		)
		s.Limits.MaxInputChars = 3000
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
		if len(added) != 5 || string(added[0]["response"]) != "0" || string(added[1]["index"]) != "1" || string(added[2]["index"]) != "2" || !strings.Contains(string(added[3]["item"]), "[elided:") || string(added[4]["tool_result"]) != `"list_dir"` {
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

func testRequestRefsCheckpoint(t *testing.T) {
	first := response(call("list_dir", `{"path":"."}`))
	first.Usage.Input, first.Usage.CachedInput = 5000, 5000
	s, p := compactionSpec(t, 10000, 5000, first, deltaResponse(`{"notes":["remember"]}`), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	events := captureRequestEvents(&s)
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	payloads := assertRequestRecords(t, *events, p.requests)
	if len(payloads) != 3 || p.requests[1].Instructions != CheckpointInstructions {
		t.Fatalf("requests=%d; missing summary request", len(payloads))
	}
	if string(payloads[2]["Keep"]) != "0" || len(p.requests[2].Items) >= len(p.requests[0].Items)+2 {
		t.Fatal("compaction did not reduce prefix/conversation")
	}
	for _, ref := range requestAppend(t, payloads[2]) {
		if strings.Contains(string(ref["item"]), "# Checkpoint") {
			return
		}
	}
	t.Fatal("checkpoint not inline")
}

func TestRequestRefsFallBackToInline(t *testing.T) {
	t.Parallel()
	packet := codex.Item{Kind: "message", Role: "user", Text: "packet"}
	out := codex.Item{Kind: "function_call_output", CallID: "call", Output: "original"}
	first := codex.Request{Instructions: "contract", Items: []codex.Item{packet}, Tools: []codex.ToolSpec{}}
	log := requestLog{previous: &first, events: []EventRecord{requestJSONEvent(t, ModelRequest, first), requestJSONEvent(t, ToolResult, out)}, outputs: map[string]codex.Item{"call": out}}
	req := first
	req.Items = append(append([]codex.Item(nil), first.Items...), out)
	for _, assemblyError := range []bool{false, true} {
		t.Run(fmt.Sprint(assemblyError), func(t *testing.T) {
			injected := false
			data, err := log.payload(req, func(events []EventRecord) ([]codex.Request, error) {
				injected = true
				if assemblyError {
					return nil, errors.New("injected assembly failure")
				}
				requests, err := AssembleRequests(events)
				if err == nil {
					requests[len(requests)-1].Items[1].Output = "different"
				}
				return requests, err
			})
			if err != nil || !injected {
				t.Fatalf("fallback error=%v injected=%t", err, injected)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			if string(fields["Keep"]) != "0" || fields["Items"] != nil || fields["Instructions"] == nil || fields["Tools"] == nil {
				t.Fatalf("fallback not full inline envelope: %s", data)
			}
			for _, ref := range requestAppend(t, fields) {
				if len(ref) != 1 || ref["item"] == nil {
					t.Fatalf("fallback reference: %v", ref)
				}
			}
			requests, err := AssembleRequests(append(append([]EventRecord(nil), log.events...), EventRecord{Kind: ModelRequest, Payload: string(data)}))
			if err != nil || !reflect.DeepEqual(requests[len(requests)-1], req) {
				t.Fatalf("inline mismatch: %v %v", requests, err)
			}
		})
	}
}

func TestRequestRefsSmall(t *testing.T) {
	t.Parallel()
	var replies []codex.Response
	for i := 1; i < 50; i++ {
		item := call("read_file", fmt.Sprintf(`{"path":"large","limit":%d}`, i))
		item.CallID = fmt.Sprintf("call-%d", i)
		replies = append(replies, response(item))
	}
	replies = append(replies, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s, p := testSpec(t, replies...)
	if err := os.WriteFile(filepath.Join(s.Worktree, "large"), []byte(strings.Repeat("data", 1000)), 0600); err != nil {
		t.Fatal(err)
	}
	events := captureRequestEvents(&s)
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	assertRequestRecords(t, *events, p.requests)
	if len(p.requests) != 50 {
		t.Fatalf("requests=%d", len(p.requests))
	}
	var stored, full int
	for _, event := range *events {
		if event.Kind == ModelRequest {
			stored += len(event.Payload)
		}
	}
	for _, req := range p.requests {
		data, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		full += len(data)
	}
	if stored*10 > full {
		t.Fatalf("reference payloads=%d, full payloads=%d; need <= 1/10", stored, full)
	}
	t.Logf("reference payloads=%d; full payloads=%d", stored, full)
}

func TestBuildRequestRefsRejectsInvalidItems(t *testing.T) {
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
