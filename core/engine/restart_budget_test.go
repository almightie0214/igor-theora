package engine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestRestartSpentSkipsOnlyContinuedFirstInput(t *testing.T) {
	t.Parallel()
	start := newClock().Now()
	first, _ := json.Marshal(codex.Response{Usage: codex.Usage{Input: 100, CachedInput: 30, Output: 5}})
	second, _ := json.Marshal(codex.Response{Usage: codex.Usage{Input: 40, CachedInput: 10, Output: 7}})
	events := []store.Event{
		{Kind: agent.ModelResponse, Payload: string(first), At: start.Add(time.Second)},
		{Kind: agent.ModelResponse, Payload: string(second), At: start.Add(2 * time.Second)},
		{Kind: "note", Payload: `{}`, At: start.Add(time.Minute)},
	}
	for _, continued := range []bool{false, true} {
		tokens, duration, err := implementSpent(store.Run{StartedAt: start}, events, continued)
		want := 112
		if continued {
			want = 42
		}
		if err != nil || tokens != want || duration != 2*time.Second {
			t.Fatalf("continued=%v spent=%d duration=%v err=%v", continued, tokens, duration, err)
		}
	}
}

func TestRestartSpentRejectsInvalidUsage(t *testing.T) {
	t.Parallel()
	start := newClock().Now()
	for _, payload := range []string{`{"Usage":{"Input":-1}}`, `{"Usage":{"Input":1,"CachedInput":2}}`, `{"Usage":{"Output":-1}}`, `{"Usage":"bad"}`, `{`} {
		_, _, err := implementSpent(store.Run{StartedAt: start}, []store.Event{{Kind: agent.ModelResponse, Payload: payload, At: start}}, false)
		if err == nil {
			t.Fatalf("accepted %s", payload)
		}
	}
	_, _, err := implementSpent(store.Run{StartedAt: start}, []store.Event{{Kind: agent.ModelRequest, Payload: `{}`, At: start.Add(-time.Second)}}, false)
	if err == nil {
		t.Fatal("accepted event before run start")
	}
}

func TestRestartDurationUsesOnlyExecutionEvents(t *testing.T) {
	t.Parallel()
	start := newClock().Now()
	for _, kind := range []string{agent.ModelRequest, agent.ModelResponse, agent.ToolCall, agent.ToolResult, "note"} {
		events := []store.Event{
			{Kind: kind, Payload: `{}`, At: start.Add(time.Minute)},
			{Kind: "note", Payload: `{"operator_answer":{"Answer":"Proceed"}}`, At: start.Add(24 * time.Hour)},
		}
		_, duration, err := implementSpent(store.Run{StartedAt: start}, events, false)
		want := time.Minute
		if kind == "note" {
			want = 0
		}
		if err != nil || duration != want {
			t.Fatalf("kind=%s duration=%v want=%v error=%v", kind, duration, want, err)
		}
	}
}

func TestRestartChecksRunLinks(t *testing.T) {
	t.Parallel()
	runs := []store.Run{
		{ID: 1, Stage: "prepare", Round: 1, Status: "succeeded"},
		{ID: 2, Stage: "implement", Round: 1, Status: "interrupted", Failure: graph.Interrupted},
		{ID: 3, Stage: "implement", Round: 1, Status: "interrupted", Failure: graph.Interrupted, Result: `{"continued_from":2}`},
	}
	if err := checkImplementOrder(runs); err != nil {
		t.Fatal(err)
	}
	runs[2].Result = `{"continued_from":1}`
	if err := checkImplementOrder(runs); err == nil {
		t.Fatal("accepted non-implement continuation link")
	}
	runs[2] = store.Run{ID: 3, Stage: "capture", Round: 1, Status: "succeeded", Result: `{"candidate_commit":"changed"}`}
	runs[1].Status, runs[1].Failure = "succeeded", ""
	runs = append(runs, store.Run{ID: 4, Stage: "review", Round: 1, Status: "interrupted", Failure: graph.Interrupted})
	if err := checkImplementOrder(runs); err == nil {
		t.Fatal("accepted review without gate")
	}
}
