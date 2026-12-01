package main

import (
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestExplicitGoalReviewFlag(t *testing.T) {
	testHome(t)
	ctx := t.Context()
	dir, s := projectStore(t)
	designOK(t, s.AddGoal(ctx, graph.Goal{ID: "G-1", Title: "Ordinary", Spec: "spec"}, []graph.Task{
		{GoalID: "G-1", ID: "T-1", Title: "Implement", Spec: "s", Status: graph.ReadyStatus, Touches: []string{"a.go"}},
		{GoalID: "G-1", ID: "T-2", Title: "Final review", Spec: "review", Status: graph.Pending, Touches: []string{"a.go"}, GoalReview: true},
	}, []graph.Edge{{GoalID: "G-1", From: "T-1", To: "T-2"}}))
	readyConsoleExecution(t, dir)
	for _, action := range []string{"start", "stop"} {
		code, out, stderr := invoke(t, dir, "goal", action, "G-1")
		if code != 0 || stderr != "" || !strings.Contains(out, "G-1") {
			t.Fatalf("goal %s: %d %q %q", action, code, out, stderr)
		}
		state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
		designOK(t, err)
		if state.Selected != (action == "start") {
			t.Fatalf("selection after %s: %+v", action, state)
		}
	}
	_, rows, _, err := consoleTasks(ctx, s, "")
	designOK(t, err)
	for _, row := range rows {
		if row["goal_review"] != (row["id"] == "T-2") {
			t.Fatalf("review flag: %+v", row)
		}
	}
}
