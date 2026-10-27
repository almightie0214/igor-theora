package store

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/graph"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestIssueCopies(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"SetGoalIssueIfMissing", checkSetGoalIssueIfMissing},
		{"IssueCloseNotes", checkIssueCloseNotes},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkSetGoalIssueIfMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	ctx := context.Background()
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "Goal", Spec: "spec"}, []graph.Task{{GoalID: "g", ID: "t", Title: "Task", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	t.Run("invalid numbers and absent Goal", func(t *testing.T) {
		for _, n := range []int{0, -1} {
			if ok, err := s.SetGoalIssueIfMissing(ctx, "g", n); ok || err == nil {
				t.Fatal(ok, err)
			}
		}
		if ok, err := s.SetGoalIssueIfMissing(ctx, "absent", 1); ok || !errors.Is(err, ErrGoalNotFound) {
			t.Fatal(ok, err)
		}
	})
	if ok, err := s.SetGoalIssueIfMissing(ctx, "g", 9); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := s.SetGoalIssueIfMissing(ctx, "g", 42); ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.Goal(ctx, "g")
	if err != nil || goal.Issue != 9 {
		t.Fatal(goal, err)
	}
	t.Run("landed Goal rejects changes", func(t *testing.T) {
		if err := completeGoal(t, s, "g"); err != nil {
			t.Fatal(err)
		}
		if ok, err := s.SetGoalIssueIfMissing(ctx, "g", 42); ok || err == nil {
			t.Fatal(ok, err)
		}
		goal, err := s.Goal(ctx, "g")
		if err != nil || goal.Issue != 9 {
			t.Fatal(goal, err)
		}
	})
}

func checkIssueCloseNotes(t *testing.T) {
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
	executionCommand(t, s, 0, "goal", "start", "h")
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

func completeGoal(t *testing.T, s *Store, goal string) error {
	tasks, err := s.Tasks(context.Background(), goal)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		r := graph.TaskRef{GoalID: goal, ID: task.ID}
		if task.ID == "goal-review" {
			moveTask(t, s, r, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
			if err := s.CompleteReviewedTask(context.Background(), goal, task.ID, "main-head", time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)); err != nil {
				return err
			}
		} else {
			if task.Status == graph.Pending {
				moveTask(t, s, r, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
			}
			moveTask(t, s, r, graph.Event{Kind: graph.AttemptStarted})
			moveTask(t, s, r, graph.Event{Kind: graph.AttemptMerged, Commit: "main-head"})
		}
	}
	return nil
}
