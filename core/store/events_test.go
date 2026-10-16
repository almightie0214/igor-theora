package store

import (
	"context"
	"encoding/json"
	"fmt"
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

func TestReadOutputGateResult(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ref := addTasks(t, s)
	ctx := context.Background()
	at := time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)
	id, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Round: 1, Stage: "gate", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	stdout := strings.Repeat("noise\n", 16000) + "--- FAIL: TestAtEnd\n    assertion\n"
	payload, err := json.Marshal(struct {
		Argv                             []string
		Stdout, Stderr                   []byte
		StdoutTruncated, StderrTruncated bool
	}{[]string{"go", "test", "./..."}, []byte(stdout), []byte("stderr end"), true, true})
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range []struct{ kind, body string }{
		{"note", "{}"}, {"tool_result", `{"call_id":"call_a","output":"not a gate"}`},
		{"tool_result", string(payload)},
	} {
		if err := s.AppendEvent(ctx, id, event.kind, event.body, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.FinishRun(ctx, id, "failed", graph.GateFailed, "{}", Usage{}, at); err != nil {
		t.Fatal(err)
	}
	call := fmt.Sprintf("gate-%d-2", id)
	want := "[gate capture truncated: stdout=true stderr=true]\n" + stdout + "\nstderr end"
	if got, err := s.ToolOutput(ctx, ref, call); err != nil || got != want {
		t.Fatalf("gate output length=%d want=%d error=%v", len(got), len(want), err)
	}
	// A new attempt has no dependency on the previous output directory.
	if _, err := s.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 2, Round: 1, Stage: "implement", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ToolOutput(ctx, ref, call); err != nil || got != want {
		t.Fatalf("new attempt lost gate output: %v", err)
	}
	for _, bad := range []string{fmt.Sprintf("gate-%d-1", id), fmt.Sprintf("gate-%d-3", id), fmt.Sprintf("gate-%d-0", id), "gate-9999999-1", "gate-999999999999999999999999999-1"} {
		if _, err := s.ToolOutput(ctx, ref, bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	for _, other := range []graph.TaskRef{{GoalID: ref.GoalID, ID: "b"}, {GoalID: "other", ID: ref.ID}} {
		if _, err := s.ToolOutput(ctx, other, call); err == nil {
			t.Fatalf("exposed gate output to %+v", other)
		}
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
