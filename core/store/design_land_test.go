package store

import (
	"context"
	"testing"
)

func TestGoalLandingOrdersDesignUpdates(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx := context.Background()
	addDesignGoal(t, s, "g", "Design A", true)
	assertDesignUpdate(t, s, designGoalJSON(t, "g", "Design B", true), "human", "Design B", 1)
	if err := s.MarkGoalLanded(ctx, "g", "head-a", "Design A"); err == nil {
		t.Fatal("stale design marked landed")
	}
	goal, err := s.Goal(ctx, "g")
	if err != nil || goal.LandedCommit != "" || goal.Design != "Design B" {
		t.Fatal("accepted update lost", goal, err)
	}
	if err := s.MarkGoalLanded(ctx, "g", "head-b", "Design B"); err != nil {
		t.Fatal("current design not marked landed", err)
	}
	_, err = s.UpdateGoal(ctx, designGoalJSON(t, "g", "Design C", true), "human")
	assertLandedRejected(t, err)
	if err := s.MarkGoalLanded(ctx, "g", "", "Design B"); err == nil {
		t.Fatal("empty landed commit accepted")
	}
}
