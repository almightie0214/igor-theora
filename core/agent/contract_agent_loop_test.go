package agent

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentLoop(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"LoopEndsOnSubmitAndIgnoresLaterCalls", checkLoopEndsOnSubmitAndIgnoresLaterCalls},
		{"TerminalConversationCanStartNextRound", checkTerminalConversationCanStartNextRound},
		{"IncompleteConversationDropsUnexecutedCalls", checkIncompleteConversationDropsUnexecutedCalls},
		{"EventsRetainRawResponseAndSinkFailure", checkEventsRetainRawResponseAndSinkFailure},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkLoopEndsOnSubmitAndIgnoresLaterCalls(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":["go test"]}`), call("write_file", `{"path":"bad","content":"bad"}`)))
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || r.Submit.Summary != "done" || len(p.requests) != 1 {
		t.Fatalf("result=%+v error=%v", r, err)
	}
	if len(r.Conversation.Items) != 3 {
		t.Fatalf("conversation=%+v", r.Conversation)
	}
}

func checkTerminalConversationCanStartNextRound(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`), call("write_file", `{"path":"ignored","content":"bad"}`)))
	r, err := Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "ignored")); !os.IsNotExist(err) {
		t.Fatal("later tool executed")
	}
	p := &queuedProvider{responses: []codex.Response{response(call("submit", `{"summary":"done again","tests_run":[]}`))}}
	s.Provider = p
	s.Prior = &r.Conversation
	s.RoundMessage = BuildRoundMessage(2, "gate failed", nil)
	_, err = Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	assertAnsweredCalls(t, p.requests[0].Items)
}

func checkIncompleteConversationDropsUnexecutedCalls(t *testing.T) {
	t.Parallel()
	partial := response(call("write_file", `{"path":"ignored","content":"bad"}`), codex.Item{Kind: "message", Role: "assistant", Text: "partial answer"})
	partial.Status = "incomplete"
	s, p := testSpec(t, partial, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	_, err := Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	assertAnsweredCalls(t, p.requests[1].Items)
	for _, item := range p.requests[1].Items {
		if item.Text == "partial answer" {
			t.Fatal("partial answer retained")
		}
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "ignored")); !os.IsNotExist(err) {
		t.Fatal("incomplete tool executed")
	}
}

func checkEventsRetainRawResponseAndSinkFailure(t *testing.T) {
	t.Parallel()
	s, _ := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[]}`), call("list_dir", `{"path":"."}`)))
	var kinds []string
	var raw codex.Response
	s.Sink = func(kind string, payload json.RawMessage) error {
		kinds = append(kinds, kind)
		if kind == ModelResponse {
			return json.Unmarshal(payload, &raw)
		}
		return nil
	}
	r, err := Run(context.Background(), s)
	if err != nil || len(raw.Items) != 2 || len(r.Conversation.Items) != 3 {
		t.Fatalf("%+v raw=%+v error=%v", r, raw, err)
	}
	if strings.Join(kinds, ",") != "model_request,model_response,tool_call,tool_result" {
		t.Fatal(kinds)
	}
	s, p := testSpec(t, response())
	failure := errors.New("event sink unavailable")
	s.Sink = func(string, json.RawMessage) error { return failure }
	_, err = Run(context.Background(), s)
	assertFailure(t, err, "internal_error")
	if !errors.Is(err, failure) || len(p.requests) != 0 {
		t.Fatalf("provider ran after sink failure: %v", err)
	}
}
