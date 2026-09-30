package flow

import (
	"context"
	"reflect"
	"testing"
)

func TestScopeClaimProjectAdmitsIndependentGoals(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	first := scopeClaim(t, r, b, "first")
	if first.Request == nil {
		t.Fatal(first)
	}
	second := scopeClaim(t, r, other, "second")
	if second.Request == nil || second.Request.RunID == first.Request.RunID {
		t.Fatal(second)
	}
	replay := scopeClaim(t, r, other, "second")
	if !replay.Replayed || !reflect.DeepEqual(replay.Request, second.Request) {
		t.Fatal(replay)
	}
}

func TestScopeClaimApprovalCannotIncludeNewTask(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	approveClaimFixture(t, r, b.Project)
	fresh := otherScopeGoal().Bundle.Tasks[0]
	b.Graph.Revision++
	for i := range b.Tasks {
		b.Tasks[i].Workflow.WorkflowRun += "-replacement"
	}
	b.Tasks = append(b.Tasks, fresh)
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "new-task", ExpectedCurrentRevision: 1, Bundle: b}); err != nil {
		t.Fatal(err)
	}
	first := scopeClaim(t, r, b, "current")
	if first.Request == nil || first.Request.Task == fresh.ID {
		t.Fatal(first)
	}
	// Existing approved a is running; the independent new Task is ready but excluded.
	next := scopeClaim(t, r, b, "not-approved")
	if next.Request != nil || next.Reason != "execution_scope_excluded" {
		t.Fatal(next)
	}
}
