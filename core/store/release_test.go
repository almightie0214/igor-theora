package store

import (
	"context"

	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func addReleaseGoal(t *testing.T, s *Store, goal string) graph.TaskRef {
	if err := s.AddGoal(context.Background(), graph.Goal{ID: goal, Title: goal}, []graph.Task{
		{GoalID: goal, ID: "a", Title: "task", Status: graph.ReadyStatus, Touches: []string{"core/store"}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	return graph.TaskRef{GoalID: goal, ID: "a"}
}

func startReleaseRun(t *testing.T, s *Store, ref graph.TaskRef, attempt int, at time.Time) int64 {
	id, err := s.StartRun(context.Background(), Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: attempt, Round: 1, Stage: "release", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestGoalIDsWithPrefix(t *testing.T) {
	s := newStore(t)
	for _, id := range []string{"fix-42-3", "fix-420-1", "other", "fix-42-1"} {
		addReleaseGoal(t, s, id)
	}
	for _, tc := range []struct {
		prefix string
		want   []string
	}{
		{"fix-42-", []string{"fix-42-1", "fix-42-3"}},
		{"", []string{"fix-42-1", "fix-42-3", "fix-420-1", "other"}},
		{"FIX-42-", nil}, {"fix-42-%", nil}, {"fix-42-_", nil}, {"' OR 1=1 --", nil},
	} {
		got, err := s.GoalIDsWithPrefix(context.Background(), tc.prefix)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("prefix %q: %v %v, want %v", tc.prefix, got, err, tc.want)
		}
	}
}
