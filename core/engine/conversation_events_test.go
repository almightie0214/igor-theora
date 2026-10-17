package engine

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConversationFromEventsDropsUnansweredCalls(t *testing.T) {
	t.Parallel()
	packet := codex.Item{Kind: "message", Role: "user", Text: "task packet"}
	reasoning := codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","encrypted_content":"opaque"}`)}
	message := codex.Item{Kind: "message", Role: "assistant", Text: "Inspect the tree."}
	unanswered := codex.Item{Kind: "function_call", CallID: "missing", Name: "git_diff", Arguments: `{}`}
	answered := codex.Item{Kind: "function_call", CallID: "done", Name: "git_status", Arguments: `{}`}
	output := codex.Item{Kind: "function_call_output", CallID: "done", Output: "clean"}
	request := conversationJSONEvent(t, agent.ModelRequest, codex.Request{Items: []codex.Item{packet}})
	response := conversationJSONEvent(t, agent.ModelResponse, codex.Response{
		Status: "completed", Items: []codex.Item{reasoning, unanswered, message, answered},
	})
	result := conversationJSONEvent(t, agent.ToolResult, output)
	tests := []struct {
		name   string
		events []store.Event
		want   []codex.Item
		ok     bool
	}{
		{"one answered call", []store.Event{request, response, result}, []codex.Item{packet, reasoning, message, answered, output}, true},
		{"no request", []store.Event{response, result}, nil, false},
		{"no events", nil, nil, false},
		{"request only", []store.Event{request}, []codex.Item{packet}, true},
		{"no results", []store.Event{request, response}, []codex.Item{packet, reasoning, message}, true},
		{"incomplete response", []store.Event{request, conversationJSONEvent(t, agent.ModelResponse, codex.Response{
			Status: "incomplete", Items: []codex.Item{reasoning, unanswered, message, answered},
		})}, []codex.Item{packet, reasoning, message}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			conversation, ok, err := conversationFromEvents(tt.events)
			if err != nil || ok != tt.ok {
				t.Fatalf("ok=%v err=%v, want ok=%v", ok, err, tt.ok)
			}
			if !ok {
				if conversation != nil {
					t.Fatal("absent conversation must be nil")
				}
				return
			}
			if conversation == nil || !reflect.DeepEqual(conversation.Items, tt.want) {
				t.Fatalf("conversation=%+v, want items=%+v", conversation, tt.want)
			}
		})
	}
	t.Run("broken payload", func(t *testing.T) {
		conversation, ok, err := conversationFromEvents([]store.Event{request, {Kind: agent.ModelResponse, Payload: `{`}})
		if err == nil || ok || conversation != nil {
			t.Fatalf("conversation=%v ok=%v err=%v", conversation, ok, err)
		}
	})
}

func TestConversationFromEventsUsesLastRequest(t *testing.T) {
	t.Parallel()
	packet := codex.Item{Kind: "message", Role: "user", Text: "task packet"}
	call := codex.Item{Kind: "function_call", CallID: "old", Name: "read_file", Arguments: `{"path":"file.go"}`}
	full := codex.Item{Kind: "function_call_output", CallID: "old", Output: "full old output"}
	elided := full
	elided.Output = "[elided: 15 bytes of read_file output]"
	round := codex.Item{Kind: "message", Role: "user", Text: "# Round 2"}
	last := []codex.Item{packet, call, elided, round}
	events := []store.Event{
		conversationJSONEvent(t, agent.ModelRequest, codex.Request{Items: []codex.Item{packet}}),
		conversationJSONEvent(t, agent.ModelResponse, codex.Response{Items: []codex.Item{call}}),
		conversationJSONEvent(t, agent.ToolResult, full),
		conversationJSONEvent(t, agent.ModelRequest, codex.Request{Items: last}),
		conversationJSONEvent(t, agent.Note, map[string]string{"provider_error": "cancelled"}),
	}
	before := append([]store.Event(nil), events...)
	conversation, ok, err := conversationFromEvents(events)
	if err != nil || !ok || conversation == nil || !reflect.DeepEqual(conversation.Items, last) {
		t.Fatalf("conversation=%+v ok=%v err=%v, want=%+v", conversation, ok, err, last)
	}
	if !reflect.DeepEqual(events, before) {
		t.Fatal("input events changed")
	}
	conversation.Items[0].Text = "changed"
	again, ok, err := conversationFromEvents(events)
	if err != nil || !ok || !reflect.DeepEqual(again.Items, last) {
		t.Fatalf("second call changed: %+v, %v", again, err)
	}
}

func TestConversationFromEventsMatchesCallIDs(t *testing.T) {
	t.Parallel()
	packet := codex.Item{Kind: "message", Role: "user", Text: "packet"}
	a := codex.Item{Kind: "function_call", CallID: "a", Name: "read_file", Arguments: `{}`}
	b := a
	b.CallID = "b"
	outA := codex.Item{Kind: "function_call_output", CallID: "a", Output: "output a"}
	outB := codex.Item{Kind: "function_call_output", CallID: "b", Output: "output b"}
	stray := codex.Item{Kind: "function_call_output", CallID: "unknown", Output: "not paired"}
	events := []store.Event{
		conversationJSONEvent(t, agent.ModelRequest, codex.Request{Items: []codex.Item{packet}}),
		conversationJSONEvent(t, agent.ModelResponse, codex.Response{Status: "completed", Items: []codex.Item{a, b}}),
		conversationJSONEvent(t, agent.ToolCall, b),
		conversationJSONEvent(t, agent.ToolResult, outB),
		conversationJSONEvent(t, agent.ToolResult, stray),
		conversationJSONEvent(t, agent.ToolResult, outA),
	}
	conversation, ok, err := conversationFromEvents(events)
	want := []codex.Item{packet, a, b, outB, outA}
	if err != nil || !ok || conversation == nil || !reflect.DeepEqual(conversation.Items, want) {
		t.Fatalf("conversation=%+v ok=%v err=%v, want=%+v", conversation, ok, err, want)
	}
}

func TestConversationFromEventsRejectsBrokenPayloads(t *testing.T) {
	t.Parallel()
	request := conversationJSONEvent(t, agent.ModelRequest, codex.Request{})
	tests := []store.Event{
		{Seq: 2, Kind: agent.ModelRequest, Payload: `{"Items":"wrong"}`},
		{Seq: 2, Kind: agent.ModelResponse, Payload: `{"Items":[{"content":42}]}`},
		{Seq: 2, Kind: agent.ToolResult, Payload: `{"type":"function_call_output","output":42}`},
		{Seq: 2, Kind: agent.ToolCall, Payload: `{`},
		{Seq: 2, Kind: agent.Note, Payload: `{`},
	}
	for _, event := range tests {
		t.Run(event.Kind, func(t *testing.T) {
			conversation, ok, err := conversationFromEvents([]store.Event{request, event})
			if err == nil || ok || conversation != nil {
				t.Fatalf("conversation=%+v ok=%v err=%v", conversation, ok, err)
			}
			if !strings.Contains(err.Error(), event.Kind+" event 2") {
				t.Fatalf("error lacks event context: %v", err)
			}
		})
	}
}

func TestConversationFromEventsKeepsThinkingBlocks(t *testing.T) {
	t.Parallel()
	packet := codex.Item{Kind: "message", Role: "user", Text: "packet"}
	thinking := codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"thinking","thinking":"plan","signature":"signed"}`)}
	redacted := codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"redacted_thinking","data":"opaque"}`)}
	events := []store.Event{
		conversationJSONEvent(t, agent.ModelRequest, codex.Request{Items: []codex.Item{packet, thinking}}),
		conversationJSONEvent(t, agent.ModelResponse, codex.Response{Items: []codex.Item{redacted}}),
	}
	conversation, ok, err := conversationFromEvents(events)
	want := []codex.Item{packet, thinking, redacted}
	if err != nil || !ok || conversation == nil || !reflect.DeepEqual(conversation.Items, want) {
		t.Fatalf("conversation=%+v ok=%v err=%v, want=%+v", conversation, ok, err, want)
	}
	if _, err := json.Marshal(codex.Request{Items: conversation.Items}); err != nil {
		t.Fatalf("restored conversation cannot be sent: %v", err)
	}
}

func TestConversationFromEventsReadsRequestRefs(t *testing.T) {
	t.Parallel()
	packet := codex.Item{Kind: "message", Role: "user", Text: "packet"}
	call := codex.Item{Kind: "function_call", CallID: "done", Name: "read_file", Arguments: `{}`}
	output := codex.Item{Kind: "function_call_output", CallID: "done", Output: "output"}
	initial := conversationJSONEvent(t, agent.ModelRequest, codex.Request{Instructions: "contract", Items: []codex.Item{packet}})
	initial.Seq = 1
	events := []store.Event{
		initial,
		conversationJSONEvent(t, agent.ModelResponse, codex.Response{Items: []codex.Item{call}}),
		conversationJSONEvent(t, agent.ToolResult, output),
		{Kind: agent.ModelRequest, Payload: `{"Keep":1,"Append":[{"response":0,"index":0},{"tool_result":"done"}]}`},
		conversationJSONEvent(t, agent.ModelRequest, map[string]any{"Instructions": agent.CheckpointInstructions, "Keep": 0, "Append": []any{map[string]any{"item": packet}}}),
		conversationJSONEvent(t, agent.ModelResponse, codex.Response{Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "checkpoint draft"}}}),
	}
	want := []codex.Item{packet, call, output}
	conversation, ok, err := conversationFromEvents(events)
	if err != nil || !ok || !reflect.DeepEqual(conversation.Items, want) {
		t.Fatalf("conversation=%+v ok=%v err=%v", conversation, ok, err)
	}
	requests, err := RunRequests(events)
	if err != nil || len(requests) != 3 || requests[1].Instructions != "contract" || !reflect.DeepEqual(requests[1].Items, want) {
		t.Fatalf("requests=%+v err=%v", requests, err)
	}
	bad := append(append([]store.Event(nil), events...), store.Event{Kind: agent.ModelRequest, Payload: `{"Keep":50,"Append":[]}`})
	if conversation, ok, err := conversationFromEvents(bad); err == nil || ok || conversation != nil {
		t.Fatalf("bad references: conversation=%+v ok=%v err=%v", conversation, ok, err)
	}
}

func TestRunRequestEventsLeavesStoredEventsUnchanged(t *testing.T) {
	t.Parallel()
	events := []store.Event{
		{Seq: 1, Kind: agent.ModelRequest, Payload: ` {"Instructions":"contract","Items":[]} `},
		{Seq: 2, Kind: agent.ModelRequest, Payload: `{"Keep":0,"Append":[{"item":{"type":"message","role":"user","content":[{"text":"new"}]}}]}`},
	}
	before := append([]store.Event(nil), events...)
	expanded, err := RunRequestEvents(events)
	if err != nil || len(expanded) != 2 {
		t.Fatalf("expanded=%+v err=%v", expanded, err)
	}
	if expanded[0] != events[0] || strings.Contains(expanded[1].Payload, `"Append"`) || !strings.Contains(expanded[1].Payload, `"Items"`) {
		t.Fatalf("incorrect projection: %+v", expanded)
	}
	if !reflect.DeepEqual(before, events) {
		t.Fatal("stored events changed")
	}
	original, err := RunRequests(events)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := RunRequests(expanded)
	if err != nil || !reflect.DeepEqual(projected, original) {
		t.Fatalf("projected=%+v original=%+v err=%v", projected, original, err)
	}
	_, err = RunRequestEvents([]store.Event{{Kind: agent.ModelRequest, Payload: `{"Keep":0,"Append":[{"item":{"type":"unknown"}}]}`}})
	if err == nil {
		t.Fatal("unsupported item serialization succeeded")
	}
}

func TestCompactRequestsUsesRunRecords(t *testing.T) {
	t.Parallel()
	events := []store.Event{
		{Seq: 10, RunID: 7, Kind: agent.ModelRequest, Payload: ` {"Instructions":"contract","Items":[]} `},
		{Seq: 12, RunID: 7, Kind: agent.ModelRequest, Payload: `{"Items":[],"Instructions":"contract"}`},
	}
	before := append([]store.Event(nil), events...)
	payloads, err := CompactRequests(events)
	if err != nil || len(payloads) != 2 || !reflect.DeepEqual(events, before) {
		t.Fatalf("payloads=%s error=%v changed=%t", payloads, err, !reflect.DeepEqual(events, before))
	}
	for i, payload := range payloads {
		events[i].Payload = string(payload)
	}
	want, err := RunRequests(before)
	if err != nil {
		t.Fatal(err)
	}
	got, err := RunRequests(events)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("requests=%+v error=%v", got, err)
	}
	if payloads, err := CompactRequests(events); err != nil || payloads != nil {
		t.Fatalf("second compact: %s, %v", payloads, err)
	}
}

func TestRestartMessage(t *testing.T) {
	t.Parallel()
	want := "# Restart\n프로세스가 재시작됐다. 마지막 기록 뒤의 tool 호출은 실행되지 않았을 수 있다. worktree는 그대로다. `git status`·`git diff`로 확인하고 계속하라."
	if restartMessage != want {
		t.Fatalf("restart message=%q", restartMessage)
	}
}

func conversationJSONEvent(t *testing.T, kind string, value any) store.Event {
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return store.Event{Kind: kind, Payload: string(payload)}
}

func TestContinuationUsesPriorMeasure(t *testing.T) {
	t.Parallel()
	packet := codex.Item{Kind: "message", Role: "user", Text: strings.Repeat("界", 29)} // 40 characters, not bytes
	request := conversationJSONEvent(t, agent.ModelRequest, codex.Request{Items: []codex.Item{packet}})
	request.Seq = 1
	events := []store.Event{
		request,
		conversationJSONEvent(t, agent.ModelResponse, codex.Response{Usage: codex.Usage{Input: 20}}), // ratio 2
		{Kind: agent.ModelRequest, Payload: `{"Keep":1,"Append":[{"item":{"type":"message","role":"user","content":[{"text":"xxxxxxxxxxxxxxxxxxxxxxxxxxxxx"}]}}]}`},
		conversationJSONEvent(t, agent.ModelResponse, codex.Response{Usage: codex.Usage{Input: 20}}), // assembled 80 / 20
		conversationJSONEvent(t, agent.ModelRequest, codex.Request{Instructions: agent.CheckpointInstructions, Items: []codex.Item{packet}}),
		conversationJSONEvent(t, agent.ModelResponse, codex.Response{Usage: codex.Usage{Input: 999}}),
		conversationJSONEvent(t, agent.ModelRequest, codex.Request{Items: []codex.Item{packet}}),
		conversationJSONEvent(t, agent.ModelResponse, codex.Response{Usage: codex.Usage{Input: 0}}),
	}
	for _, end := range []int{4, 6, 8} {
		conversation, ok, err := conversationFromEvents(events[:end])
		if err != nil || !ok || conversation.CharsPerToken != 4 {
			t.Fatalf("end=%d conversation=%+v ok=%t err=%v", end, conversation, ok, err)
		}
	}
	conversation, ok, err := conversationFromEvents(events[:1])
	if err != nil || !ok || conversation.CharsPerToken != 0 || agent.ContinuationFits(conversation.Items, 500000, conversation.CharsPerToken) {
		t.Fatalf("unmeasured conversation=%+v ok=%t err=%v", conversation, ok, err)
	}
}

func TestUnmeasuredDesignStartsFresh(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	prior := seedDesignPrior(t, f, "", f.base, nil, false)
	// There is an input snapshot, but no response from which to measure tokens.
	designEvent(t, f, prior.RunID, agent.ModelRequest, codex.Request{Items: []codex.Item{{Kind: "message", Role: "user", Text: "old packet"}}})
	requests := designerRequests(t, f)
	next := queueDesign(t, f, prior.ChatID, "next")
	f.tick()
	finishDesigner(t, f)
	req := readDesignRequest(t, requests)
	if len(req.Items) != 1 || !strings.HasPrefix(req.Items[0].Text, "# Chat\n") {
		t.Fatal("unmeasured turn continued")
	}
	row := readDesignTurn(t, f, next)
	events, err := f.db.Events(f.ctx, row.RunID)
	if err != nil || continuedNote(events) != 0 || !strings.Contains(f.log.String(), "continuation input does not fit") {
		t.Fatalf("unmeasured turn note/log: %v %s", err, f.log.String())
	}
}
