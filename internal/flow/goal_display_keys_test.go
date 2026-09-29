package flow

import (
	"context"
	"regexp"
	"testing"
)

func TestGoalDisplayKeysSurviveRevisionsAndNewGoals(t *testing.T) {
	ctx := context.Background()
	db := fileDatabase(t, storePath(t))
	r, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	b := validBundle()
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "first", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	before, err := r.QueryTaskList(ctx, b.Project)
	if err != nil {
		t.Fatal(err)
	}
	key := before.Goals[0].DisplayKey
	if !regexp.MustCompile(`^[A-Z]{3}1$`).MatchString(key) {
		t.Fatalf("invalid alias %q", key)
	}
	second := validBundle()
	second.ID = "aaa-new-goal"
	second.Key = "second"
	second.Graph.ID = "second-graph"
	second.Tasks[0].ID = "second-task"
	second.Tasks[0].Workflow.WorkflowRun = "second-execution"
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "second", Bundle: second}); err != nil {
		t.Fatal(err)
	}
	b.Graph.Revision = 2
	b.Tasks[0].Workflow.WorkflowRun = "exec-replacement"
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "revision", ExpectedCurrentRevision: 1, Bundle: b}); err != nil {
		t.Fatal(err)
	}
	r, err = Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	after, err := r.QueryTaskList(ctx, b.Project)
	if err != nil {
		t.Fatal(err)
	}
	assertGoalDisplayKeys(t, after, b, second, key)
}

func assertGoalDisplayKeys(t *testing.T, after TaskListProjection, b, second GoalBundle, key string) {
	t.Helper()
	if len(after.Goals) != 2 {
		t.Fatal(after)
	}
	for _, goal := range after.Goals {
		if goal.Bundle.ID == b.ID && (goal.DisplayKey != key || goal.Bundle.Key != b.Key) {
			t.Fatal("existing identity changed", goal)
		}
		if goal.Bundle.ID == second.ID && goal.DisplayKey != key[:3]+"2" {
			t.Fatal("new goal renumbered aliases", goal)
		}
	}
}

func TestGoalPrefixCollisionResolution(t *testing.T) {
	used := map[string]bool{}
	first := availableGoalPrefix("workspace", used)
	used[first] = true
	second := availableGoalPrefix("workspace", used)
	if first == second || len(first) != 3 || len(second) != 3 {
		t.Fatal(first, second)
	}
	if first != availableGoalPrefix("workspace", map[string]bool{}) {
		t.Fatal("prefix changed on restart")
	}
}
