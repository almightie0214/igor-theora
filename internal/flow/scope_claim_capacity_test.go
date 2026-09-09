package flow

import (
	"context"
	"testing"
)

func TestScopeClaimProjectCapacityCountsOtherGoals(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	limits := ExecutionLimits{Concurrency: 1}
	caller := ExecutionPolicyCaller{Project: b.Project, Principal: "operator", Operator: true, AuthorityRevision: "crew", CrewCeiling: limits, ProjectCeiling: limits}
	if _, err := r.UpdateExecutionPolicy(ctx, caller, UpdateExecutionPolicyCommand{Project: b.Project, CommandID: "one", ExpectedRevision: 1, Limits: limits, Reason: "shared limit"}); err != nil {
		t.Fatal(err)
	}
	first := scopeClaim(t, r, b, "first")
	if first.Request == nil {
		t.Fatal(first)
	}
	blocked := scopeClaim(t, r, other, "blocked")
	if blocked.Request != nil || blocked.Reason != "capacity_wait" {
		t.Fatal(blocked)
	}
	settleScopeTask(t, r, *first.Request)
	replay := scopeClaim(t, r, other, "blocked")
	if !replay.Replayed || replay.Request != nil || replay.Reason != blocked.Reason {
		t.Fatal(replay)
	}
	next := scopeClaim(t, r, other, "new-command")
	if next.Request == nil || next.Request.ExecutionPolicy.Revision != 2 {
		t.Fatal(next)
	}
}

func TestScopeClaimApprovalCannotIncludeNewTask(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	approveClaimFixture(t, r, b.Project)
	fresh := otherScopeGoal().Bundle.Tasks[0]
	b.Graph.Revision++
	for i := range b.Tasks {
		b.Tasks[i].Graph.Revision.Revision++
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
