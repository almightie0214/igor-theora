package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAddGoalIssueInsert(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// A later UPDATE cannot satisfy this test: the first row must contain issue.
	if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER check_issue BEFORE INSERT ON goals WHEN NEW.id = 'g' AND NEW.issue != 42 BEGIN SELECT RAISE(ABORT, 'issue absent at insert'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "Goal", Spec: "spec", Issue: 42}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	goal, err := s.Goal(ctx, "g")
	if err != nil || goal.Issue != 42 {
		t.Fatal(goal, err)
	}
}

func TestSetGoalIssueIfMissing(t *testing.T) {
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
