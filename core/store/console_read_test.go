package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestConsoleTasks(t *testing.T) {
	s, _ := newExecutionStore(t)
	ctx := context.Background()
	addExecutionGoal(t, s, "a", "x", "y")
	addExecutionGoal(t, s, "b", "goal-review")
	generation := executionCommand(t, s, 0, "task", "start", "a/y")
	generation = executionCommand(t, s, generation, "task", "start", "b/goal-review")
	id, _, err := s.StartGoalReviewRun(ctx, "b", "goal-review", DesignHash(""), time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC))
	if err != nil || id == 0 {
		t.Fatalf("review: %d %v", id, err)
	}
	rows, err := s.ConsoleTasks(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	var want []ConsoleTask
	for _, goal := range []string{"a", "b"} {
		tasks, err := s.Tasks(ctx, goal)
		if err != nil {
			t.Fatal(err)
		}
		for _, task := range tasks {
			state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: goal, ID: task.ID})
			if err != nil {
				t.Fatal(err)
			}
			want = append(want, ConsoleTask{task, state})
		}
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("got %+v, want %+v", rows, want)
	}
	t.Run("old columns and invalid rows", func(t *testing.T) {
		// Old read-only DBs must not need any execution columns or a migration.
		for _, query := range []string{"ALTER TABLE tasks DROP COLUMN execution_selected", "ALTER TABLE tasks DROP COLUMN command_generation", "ALTER TABLE goals DROP COLUMN first_request_order"} {
			if _, err := s.db.Exec(query); err != nil {
				t.Fatal(err)
			}
		}
		rows, err = s.ConsoleTasks(ctx, false)
		if err != nil {
			t.Fatal(err)
		}
		for i := range want {
			want[i].Execution = TaskExecution{}
		}
		if !reflect.DeepEqual(rows, want) {
			t.Fatalf("old DB: got %+v, want %+v", rows, want)
		}
		if _, err := s.ConsoleTasks(ctx, true); err == nil {
			t.Fatal("missing execution columns accepted")
		}
		if _, err := s.db.Exec(`UPDATE tasks SET touches='not json' WHERE goal_id='a' AND id='x'`); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ConsoleTasks(ctx, false); err == nil {
			t.Fatal("invalid Task JSON accepted")
		}
	})
}

func TestConsoleEdges(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	addTasks(t, s)
	if err := s.AddGoal(ctx, graph.Goal{ID: "h"}, []graph.Task{{GoalID: "h", ID: "z", Status: graph.Pending}}, []graph.Edge{{GoalID: "h", FromGoal: "g", From: "b", To: "z"}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ConsoleEdges(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var want []graph.Edge
	// Each destination owns its incoming edges; outgoing cross-Goal edges appear
	// only once in the batched result, in the same order as Edges.
	for _, goal := range []string{"g", "h"} {
		edges, err := s.Edges(ctx, goal)
		if err != nil {
			t.Fatal(err)
		}
		for _, edge := range edges {
			if edge.GoalID == goal {
				want = append(want, edge)
			}
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestIssueCloseNotes(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	addTasks(t, s)
	at := time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)
	var ids []int64
	for _, stage := range []string{"merge", "merge", "implement"} {
		id, err := s.StartRun(ctx, Run{GoalID: "g", TaskID: "a", Attempt: 1, Stage: stage, StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	for _, event := range []struct {
		run           int64
		kind, payload string
	}{
		{ids[0], "note", `{"issue_close_failed":10}`},
		{ids[1], "note", `{"issue_close_failed":20}`},
		{ids[0], "note", `{"issue_close_failed":99}`}, // later seq on older run
		{ids[1], "note", `{"ISSUE_CLOSE_FAILED":20}`},
		{ids[1], "note", `{"issue_close_faile\u0064":21}`},
		{ids[1], "note", `{"issue_close_failed":0}`},
		{ids[1], "note", `{"issue_close_failed":-1}`},
		{ids[1], "note", `{"issue_close_failed":"bad"}`},
		{ids[1], "note", `["issue_close_failed"]`},
		{ids[1], "note", `{"other":100}`},
		{ids[1], "tool_result", `{"issue_close_failed":100}`},
		{ids[2], "note", `{"issue_close_failed":100}`},
	} {
		if err := s.AppendEvent(ctx, event.run, event.kind, event.payload, at); err != nil {
			t.Fatal(err)
		}
	}
	// A Goal review note is included, even though it has no positive attempt.
	addExecutionGoal(t, s, "h", "goal-review")
	id, _, err := s.StartGoalReviewRun(ctx, "h", "goal-review", DesignHash(""), at)
	if err != nil || id == 0 {
		t.Fatalf("review: %d %v", id, err)
	}
	if err := s.AppendEvent(ctx, id, "note", `{"issue_close_failed":30}`, at); err != nil {
		t.Fatal(err)
	}
	got, err := s.IssueCloseNotes(ctx)
	want := map[string]int{"g/a": 21, "h/goal-review": 30}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v %v, want %v", got, err, want)
	}
}

func TestConsoleReadsCanceled(t *testing.T) {
	s := newStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, tasksErr := s.ConsoleTasks(ctx, false)
	_, edgesErr := s.ConsoleEdges(ctx)
	_, notesErr := s.IssueCloseNotes(ctx)
	for _, err := range []error{tasksErr, edgesErr, notesErr} {
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled read: %v", err)
		}
	}
}
