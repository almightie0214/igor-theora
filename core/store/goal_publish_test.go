package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestGoalPublicationNumbersPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "Goal", Spec: "spec"}, []graph.Task{{GoalID: "g", ID: "t", Title: "Task", Spec: "spec", Status: graph.ReadyStatus}}, nil); err != nil {
		t.Fatal(err)
	}
	t.Run("invalid numbers and missing Goal", func(t *testing.T) {
		for _, set := range []func(context.Context, string, int) error{s.SetGoalIssue, s.SetGoalPR} {
			for _, n := range []int{0, -1} {
				if err := set(ctx, "g", n); err == nil {
					t.Fatalf("accepted %d", n)
				}
			}
			if err := set(ctx, "absent", 1); !errors.Is(err, ErrGoalNotFound) {
				t.Fatalf("missing Goal: %v", err)
			}
		}
	})
	if err := s.SetGoalIssue(ctx, "g", 9); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGoalPR(ctx, "g", 7); err != nil {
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
	if err != nil || goal.Issue != 9 || goal.PR != 7 {
		t.Fatalf("goal=%+v err=%v", goal, err)
	}
	t.Run("landed Goal rejects changes", func(t *testing.T) {
		if err := s.MarkGoalLanded(ctx, "g", "head", goal.Design); err != nil {
			t.Fatal(err)
		}
		for _, set := range []func(context.Context, string, int) error{s.SetGoalIssue, s.SetGoalPR} {
			if err := set(ctx, "g", 99); err == nil {
				t.Fatal("changed landed Goal")
			}
		}
		goal, err = s.Goal(ctx, "g")
		if err != nil || goal.Issue != 9 || goal.PR != 7 {
			t.Fatalf("rejection mutated Goal: %+v %v", goal, err)
		}
	})
}
