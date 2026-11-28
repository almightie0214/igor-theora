package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestIssueCopies(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"SetGoalIssueIfMissing", checkSetGoalIssueIfMissing},
		{"DeliveryState", checkIssueDeliveryState},
		{"IssueCloseFailures", checkIssueCloseFailures},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkSetGoalIssueIfMissing(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	for range 3 {
		if err := s.AddGoal(ctx, graph.Goal{Title: "Goal"}, []graph.Task{{Title: "Task", Status: graph.ReadyStatus}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := completeGoal(t, s, "G-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseGoal(ctx, "G-3", "cancelled", "human"); err != nil {
		t.Fatal(err)
	}
	checkInvalidIssueNumbers(t, s)
	for i, id := range []string{"G-1", "G-2", "G-3"} {
		if ok, err := s.SetGoalIssueIfMissing(ctx, id, i+9); !ok || err != nil {
			t.Fatal(id, ok, err)
		}
		if ok, err := s.SetGoalIssueIfMissing(ctx, id, 42); ok || err != nil {
			t.Fatal(id, ok, err)
		}
		goal, err := s.Goal(ctx, id)
		if err != nil || goal.Issue != i+9 {
			t.Fatal(goal, err)
		}
	}
}

func checkIssueDeliveryState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	ctx := context.Background()
	ref := addTasks(t, s)
	copies, err := s.IssueCopies(ctx)
	if err != nil || len(copies) != 1 {
		t.Fatalf("copies: %+v %v", copies, err)
	}
	checkInitialIssueCopy(t, s, copies[0])
	if err := completeGoal(t, s, "G-1"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.SetGoalIssueIfMissing(ctx, "G-1", 9); !ok || err != nil {
		t.Fatal(ok, err)
	}
	for _, err := range []error{s.SetIssueCard(ctx, "G-1", "card-hash"), s.SetIssueClosed(ctx, "G-1", -1), s.SetIssueNoted(ctx, ref)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	copies, err = s.IssueCopies(ctx)
	if err != nil || len(copies) != 1 {
		t.Fatal(copies, err)
	}
	copy := copies[0]
	got := []any{copy.Goal.Issue, copy.Card, copy.Closed, copy.Noted["T-1"], copy.Noted["T-2"], graph.GoalStatus(copy.Tasks)}
	if !reflect.DeepEqual(got, []any{9, "card-hash", -1, true, false, "done"}) {
		t.Fatal(copy)
	}
	checkFinishedIssueCopy(t, s)
}

func checkInvalidIssueNumbers(t *testing.T, s *Store) {
	ctx := context.Background()
	for _, n := range []int{0, -1} {
		if ok, err := s.SetGoalIssueIfMissing(ctx, "G-1", n); ok || err == nil {
			t.Fatal(ok, err)
		}
	}
	if ok, err := s.SetGoalIssueIfMissing(ctx, "absent", 1); ok || !errors.Is(err, ErrGoalNotFound) {
		t.Fatal(ok, err)
	}
}

func checkInitialIssueCopy(t *testing.T, s *Store, copy IssueCopy) {
	ctx := context.Background()
	goal, err := s.Goal(ctx, "G-1")
	if err != nil || !reflect.DeepEqual(copy.Goal, goal) {
		t.Fatal(copy.Goal, goal, err)
	}
	tasks, err := s.Tasks(ctx, "G-1")
	if err != nil || !reflect.DeepEqual(copy.Tasks, tasks) || copy.Card != "" || copy.Closed != 0 {
		t.Fatal(copy, tasks, err)
	}
	for _, task := range tasks {
		if noted, ok := copy.Noted[task.ID]; !ok || noted {
			t.Fatal("new task delivery state", task, copy.Noted)
		}
	}
}

func checkFinishedIssueCopy(t *testing.T, s *Store) {
	ctx := context.Background()
	for _, err := range []error{s.SetIssueCard(ctx, "absent", "x"), s.SetIssueClosed(ctx, "absent", 1), s.SetIssueClosed(ctx, "G-1", 2), s.SetIssueNoted(ctx, graph.TaskRef{GoalID: "G-1", ID: "absent"})} {
		if err == nil {
			t.Fatal("invalid delivery write accepted")
		}
	}
	if err := s.SetIssueClosed(ctx, "G-1", 1); err != nil {
		t.Fatal(err)
	}
	copies, err := s.IssueCopies(ctx)
	if err != nil || len(copies) != 0 {
		t.Fatal("delivered Goal still pending", copies, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.IssueCopies(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func checkIssueCloseFailures(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	addTasks(t, s)
	if ok, err := s.SetGoalIssueIfMissing(ctx, "G-1", 7); !ok || err != nil {
		t.Fatal(ok, err)
	}
	for _, closed := range []int{0, -1, 1} {
		if err := s.SetIssueClosed(ctx, "G-1", closed); err != nil {
			t.Fatal(err)
		}
		if err := s.SetIssueClosed(ctx, DesignGoal, -1); err != nil {
			t.Fatal(err)
		}
		failures, err := s.IssueCloseFailures(ctx)
		want := map[string]int{}
		if closed == -1 {
			want["G-1"] = 7
		}
		if err != nil || !reflect.DeepEqual(failures, want) {
			t.Fatal(failures, err, want)
		}
	}
}

func completeGoal(t *testing.T, s *Store, goal string) error {
	tasks, err := s.Tasks(context.Background(), goal)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		r := graph.TaskRef{GoalID: goal, ID: task.ID}
		if task.GoalReview {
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
