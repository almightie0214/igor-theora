package flow

import (
	"errors"
	"testing"
)

func TestTaskCompletionNewStartStillRequiresFreshPrerequisite(t *testing.T) {
	r, source := settlementFixture(t)
	old := successResult(source)
	old.CommandID, old.ResultID = "old-prerequisite", "old-prerequisite"
	if _, err := r.Settle(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	started := startFreshWorkflowRecovery(t, r, source)
	next, err := r.Claim(t.Context(), ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "new-prerequisite"})
	if err != nil || next.Request == nil {
		t.Fatal(next, err)
	}
	q := *next.Request
	material, err := r.ReadClaimMaterial(t.Context(), q)
	if err != nil || material.WorkUnit.AuthoredWork != "n-a" || q.WorkflowRun != started.Workflows[0].WorkflowRun {
		t.Fatal("old accepted prerequisite was reused", material, err)
	}
	fail := successResult(q)
	fail.CommandID, fail.ResultID, fail.Class, fail.Outcome, fail.Outputs = "failed-prerequisite", "failed-prerequisite", "fatal_failure", "", nil
	if _, err = r.Settle(t.Context(), fail); err != nil {
		t.Fatal(err)
	}
	blocked, err := r.Claim(t.Context(), ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "dependent-must-wait"})
	if err != nil || blocked.Request != nil {
		t.Fatal("failed prerequisite bypassed", blocked, err)
	}
}

func TestTaskCompletionNewStartPreservesOriginalUnknownOperation(t *testing.T) {
	r, _, command := operationFixture(t)
	q := claimOperation(t, r, command)
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "git", "repo"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(t.Context(), q, "git", false); err != nil {
		t.Fatal(err)
	}
	joinExecutionFixture(t, r, q.Project, q.RunID)
	result := successResult(q)
	result.CommandID, result.ResultID, result.Class, result.EffectState, result.Outcome, result.Outputs = "unknown-old", "unknown-old", "effect_unknown", "unknown", "", nil
	if _, err := r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	before := readOperationSource(t, r, q, "git")
	started := startFreshWorkflowRecovery(t, r, q)
	after := readOperationSource(t, r, q, "git")
	if after.Operation.State != "unknown" || after.Operation != before.Operation || started.Workflows[0].WorkflowRun == q.WorkflowRun {
		t.Fatal("Start changed unresolved original operation", before, after)
	}
	assertOldOperationOccupancy(t, r, q, 0)
	if _, err := r.ReserveExecutionOperation(t.Context(), q, "git-late", "repo"); !errors.Is(err, ErrStaleRun) {
		t.Fatal("old operation dispatched", err)
	}
}
