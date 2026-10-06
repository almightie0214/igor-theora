package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestToolOutputTaskScope(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)
	if err := s.AddGoal(ctx, graph.Goal{ID: "other", Title: "other", Spec: "spec"}, []graph.Task{{GoalID: "other", ID: "a", Title: "a", Spec: "spec", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		goal, task, kind, call, output string
		attempt, round                 int
	}{
		{"g", "a", "tool_result", "old", "original\n글\n[truncated 100 bytes]", 1, 1},
		{"g", "a", "tool_result", "new", "", 2, 2},
		{"g", "b", "tool_result", "old", "another task", 1, 1},
		{"other", "a", "tool_result", "old", "another goal", 1, 1},
		{"g", "a", "note", "old", "not a tool result", 2, 2},
		{"g", "a", "tool_result", "duplicate", "first", 1, 1},
		{"g", "a", "tool_result", "duplicate", "latest", 2, 2},
	} {
		id, err := s.StartRun(ctx, Run{GoalID: tc.goal, TaskID: tc.task, Attempt: tc.attempt, Round: tc.round, Stage: "implement", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(map[string]string{"type": "function_call_output", "call_id": tc.call, "output": tc.output})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendEvent(ctx, id, tc.kind, string(payload), at); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(ctx, id, "interrupted", graph.Interrupted, "null", Usage{}, at.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	for call, want := range map[string]string{"old": "original\n글\n[truncated 100 bytes]", "new": "", "duplicate": "latest"} {
		if got, err := s.ToolOutput(ctx, ref, call); err != nil || got != want {
			t.Fatalf("call=%s output=%q error=%v; want %q", call, got, err, want)
		}
	}
	for _, call := range []string{"", "missing", `old" OR 1=1 --`} {
		if _, err := s.ToolOutput(ctx, ref, call); err == nil {
			t.Fatalf("accepted call %q", call)
		}
	}
	if _, err := s.ToolOutput(ctx, graph.TaskRef{GoalID: "g", ID: "absent"}, "old"); err == nil {
		t.Fatal("accepted call from absent Task")
	}
}

func TestToolOutputStorageError(t *testing.T) {
	s := newStore(t)
	ref := addTasks(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ToolOutput(context.Background(), ref, "old"); err == nil || !strings.Contains(err.Error(), "read tool output") {
		t.Fatalf("storage error = %v", err)
	}
}
