package flow

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestProjectAdmissionApprovalPauseAndPolicyFences(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	c := ProjectClaimCommand{Project: b.Project, CommandID: "unapproved"}
	result, err := r.ClaimProject(ctx, c)
	if err != nil || result.Reason != "execution_scope_required" || result.Request != nil {
		t.Fatal(result, err)
	}
	approveClaimFixture(t, r, b.Project)
	scope, err := r.QueryExecutionScope(ctx, b.Project)
	if err != nil {
		t.Fatal(err)
	}
	limits := ExecutionLimits{Concurrency: 1}
	caller := ExecutionPolicyCaller{Project: b.Project, Principal: "operator", Operator: true, AuthorityRevision: "authority", CrewCeiling: limits, ProjectCeiling: limits}
	if _, err = r.SetExecutionPaused(ctx, caller, SetExecutionPausedCommand{Project: b.Project, CommandID: "pause", ExpectedScopeRevision: scope.Revision, Paused: true, Reason: "pause"}); err != nil {
		t.Fatal(err)
	}
	c.CommandID = "paused-claim"
	result, err = r.ClaimProject(ctx, c)
	if err != nil || result.Reason != "execution_paused" || result.Request != nil {
		t.Fatal(result, err)
	}
	if _, err = r.SetExecutionPaused(ctx, caller, SetExecutionPausedCommand{Project: b.Project, CommandID: "resume", ExpectedRevision: 1, ExpectedScopeRevision: scope.Revision, Reason: "resume"}); err == nil {
		t.Fatal("resume exceeded new authority ceiling")
	}
}

func TestProjectAdmissionSharedPolicyAndReplayReopen(t *testing.T) {
	r, b, _ := projectTwoGoals(t)
	ctx := context.Background()
	limits := ExecutionLimits{Concurrency: 1}
	caller := ExecutionPolicyCaller{Project: b.Project, Principal: "operator", Operator: true, AuthorityRevision: "authority", CrewCeiling: limits, ProjectCeiling: limits}
	if _, err := r.UpdateExecutionPolicy(ctx, caller, UpdateExecutionPolicyCommand{Project: b.Project, CommandID: "limit", ExpectedRevision: 1, Limits: limits, Reason: "shared limit"}); err != nil {
		t.Fatal(err)
	}
	c := ProjectClaimCommand{Project: b.Project, CommandID: "one"}
	first, err := r.ClaimProject(ctx, c)
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	c.CommandID = "two"
	next, err := r.ClaimProject(ctx, c)
	if err != nil || next.Request != nil || next.Reason != "capacity_wait" {
		t.Fatal(next, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	if err = r.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	c.CommandID = "one"
	replay, err := r.ClaimProject(ctx, c)
	if err != nil || !replay.Replayed || replay.Request.RunID != first.Request.RunID {
		t.Fatal(replay, err)
	}
	c.ReplayClass = ReplaySideEffectFree
	if _, err = r.ClaimProject(ctx, c); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal(err)
	}
}

func TestProjectAdmissionShrinkDoesNotAddNewGoal(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	approveClaimFixture(t, r, b.Project)
	approveUntil(t, r, b, "only-a", "a")
	a := projectScopeClaim(t, r, b.Project, "a")
	other := otherScopeGoal().Bundle
	if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "new-goal", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	settleScopeTask(t, r, a)
	receipt, err := r.ClaimProject(ctx, ProjectClaimCommand{Project: b.Project, CommandID: "after-a"})
	if err != nil || receipt.Request != nil || receipt.Reason != "scope_complete" {
		t.Fatal(receipt, err)
	}
	assertExcludedTasksPending(t, r, b.Project, []string{"b", "c", "d", "e", "f", "g", "other-task"})
}
