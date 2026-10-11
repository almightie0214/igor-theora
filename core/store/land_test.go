package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestLatestGoalMergedTaskUsesCommitHistory(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if err := s.AddGoal(ctx, graph.Goal{ID: "g", Title: "g"}, []graph.Task{
		{GoalID: "g", ID: "a-late", Title: "late", Status: graph.ReadyStatus},
		{GoalID: "g", ID: "z-early", Title: "early", Status: graph.ReadyStatus},
	}, nil); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"z-early", "a-late"} {
		ref := graph.TaskRef{GoalID: "g", ID: id}
		moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: id})
	}
	compare := func(_ context.Context, a, b string) (bool, error) { return a == "z-early" && b == "a-late", nil }
	task, _, err := s.LatestGoalMergedTask(ctx, "g", compare)
	if err != nil || task.ID != "a-late" {
		t.Fatalf("latest %+v %v", task, err)
	}
	_, _, err = s.LatestGoalMergedTask(ctx, "absent", compare)
	if !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("empty Goal: %v", err)
	}
	cause := errors.New("cannot read commit")
	_, _, err = s.LatestGoalMergedTask(ctx, "g", func(context.Context, string, string) (bool, error) { return false, cause })
	if !errors.Is(err, cause) {
		t.Fatalf("lost ancestry failure: %v", err)
	}
	_, _, err = s.LatestGoalMergedTask(ctx, "g", func(context.Context, string, string) (bool, error) { return false, nil })
	if err == nil || !strings.Contains(err.Error(), "divergent histories") {
		t.Fatalf("divergent history accepted: %v", err)
	}
}
