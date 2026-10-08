package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestReadOutputReturnsRetiredResult(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	oldID, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: "implement", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&text, "original 글 %d\n", i)
	}
	data, err := json.Marshal(codex.Item{Kind: "function_call_output", CallID: "retired", Output: text.String()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.AppendEvent(f.ctx, oldID, agent.ToolResult, string(data), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, oldID, "interrupted", graph.Interrupted, "null", store.Usage{}, f.clock.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"implementer", "reviewer"} {
		id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 2, Round: 2, Stage: roleStage(role), StartedAt: f.clock.Now().Add(time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		a := &attemptState{task: f.task("t1"), runID: id, worktree: f.dir, round: 2}
		spec := f.e.agentSpec(f.ctx, a, role)
		if raw, err := spec.ReadOutput("retired"); err != nil || raw != text.String() {
			t.Fatalf("stored original=%q error=%v", raw, err)
		}
		if _, err := spec.ReadOutput("missing"); err == nil {
			t.Fatal("unknown call ID accepted")
		}
		f.provider.set("t1/"+role, func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return codex.Response{Status: "completed", Items: []codex.Item{
					{Kind: "function_call", Name: "read_output", CallID: "default", Arguments: `{"call_id":"retired"}`},
					{Kind: "function_call", Name: "read_output", CallID: "slice", Arguments: `{"call_id":"retired","offset":299,"limit":1}`},
					{Kind: "function_call", Name: "read_output", CallID: "all", Arguments: `{"call_id":"retired","limit":2000}`},
					{Kind: "function_call", Name: "read_output", CallID: "unknown", Arguments: `{"call_id":"missing"}`},
				}}, nil
			}
			assertReadOutputItems(t, req.Items)
			if role == "reviewer" {
				return passReview(), nil
			}
			return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "function_call", Name: "submit", CallID: "done", Arguments: `{"summary":"done","tests_run":[]}`}}}, nil
		})
		if _, err := agent.Run(f.ctx, spec); err != nil {
			t.Fatal(err)
		}
	}
}

func roleStage(role string) string {
	if role == "reviewer" {
		return "review"
	}
	return "implement"
}

func assertReadOutputItems(t *testing.T, items []codex.Item) {
	outputs := map[string]string{}
	for _, item := range items {
		if item.Kind == "function_call_output" {
			outputs[item.CallID] = item.Output
		}
	}
	if out := outputs["default"]; !strings.HasPrefix(out, "retired: 300 lines, showing 1-200\n1: original 글 1\n") || !strings.HasSuffix(out, "200: original 글 200\n") || strings.Count(out, "\n") != 201 {
		t.Fatalf("default read_output=%q", out)
	}
	if out := outputs["slice"]; out != "retired: 300 lines, showing 299-299\n299: original 글 299\n" {
		t.Fatalf("partial read_output=%q", out)
	}
	if out := outputs["all"]; !strings.HasPrefix(out, "retired: 300 lines, showing 1-300\n") || !strings.HasSuffix(out, "300: original 글 300\n") || strings.Count(out, "\n") != 301 {
		t.Fatalf("full read_output=%q", out)
	}
	if out := outputs["unknown"]; !strings.HasPrefix(out, "tool_error: unknown call_id") {
		t.Fatalf("unknown read_output=%q", out)
	}
}
