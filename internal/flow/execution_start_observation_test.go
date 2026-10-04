package flow

import (
	"errors"
	"testing"
)

func TestLateStoppedExecutionObservationStaysWithOriginalWorkflow(t *testing.T) {
	r, b, caller := scopedControlFixture(t)
	target := ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}
	p := mustStartPreview(t, r, caller, target, StartExact)
	startFromPreview(t, r, caller, p, "old-start")
	work := currentFixtureWork(t, r, ExecutionRequest{Project: b.Project, Goal: b.ID, Task: target.Task}, b.Tasks[0].Workflow.Units[0].ID)
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "old-claim", Resources: map[WorkID]ExecutionResources{work: {OperationKeys: []string{"shared-repository"}}}})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	old := *claim.Request
	if _, err = r.StopExecution(t.Context(), caller, StopExecutionCommand{Target: target, CommandID: "stop-old", ExpectedGeneration: p.HoldGeneration, Reason: "stop"}); err != nil {
		t.Fatal(err)
	}
	p = mustStartPreview(t, r, caller, target, StartExact)
	started := startFromPreview(t, r, caller, p, "new-start")
	assertRetiredClaimCannotDispatch(t, r, old)
	result := SettleCommand{Project: old.Project, CommandID: "late-old", RunID: old.RunID, Epoch: old.Epoch, ClaimToken: old.ClaimToken, ResultID: "late-old-result", Class: "parked", Reason: "cancelled", EffectState: "settled"}
	wrong := result
	wrong.ClaimToken = "wrong-token"
	if _, err = r.ObserveExecution(t.Context(), wrong); !errors.Is(err, ErrStaleRun) {
		t.Fatal("wrong identity observed", err)
	}
	observation, err := r.ObserveExecution(t.Context(), result)
	if err != nil || observation.RunID != old.RunID {
		t.Fatal("late old observation rejected", observation, err)
	}
	if _, err = r.AcceptExecution(t.Context(), result); !errors.Is(err, ErrStaleRun) {
		t.Fatal("old result accepted into current workflow", err)
	}
	assertRetiredObservationReleasedOnlyOldClaim(t, r, old, started.Workflows[0].WorkflowRun)
	if _, err = r.ObserveExecution(t.Context(), result); err != nil {
		t.Fatal("exact observation replay failed", err)
	}
	runner := ExecutionRunner{root: r, ctx: t.Context()}
	if err = runner.observeAndAccept(result); err != nil {
		t.Fatal("runner did not observe retired cancellation", err)
	}
	pending, err := r.pendingExecutionAcceptances(t.Context(), old.Project)
	if err != nil || len(pending) != 0 {
		t.Fatal("retired result kept acceptance pending", pending, err)
	}
}

func assertRetiredClaimCannotDispatch(t *testing.T, r Root, old ExecutionRequest) {
	t.Helper()
	called := false
	err := r.WithExecutionClaim(t.Context(), ExecutionClaim{Project: old.Project, RunID: old.RunID, Epoch: old.Epoch, ClaimToken: old.ClaimToken}, func() error { called = true; return nil })
	if !errors.Is(err, ErrStaleRun) || called {
		t.Fatal("old claim dispatched after new Start", called, err)
	}
	if _, err = r.ReserveExecutionOperation(t.Context(), old, "process-late", "shared-repository"); !errors.Is(err, ErrStaleRun) {
		t.Fatal("old operation dispatched", err)
	}
}

func assertRetiredObservationReleasedOnlyOldClaim(t *testing.T, r Root, old ExecutionRequest, currentWorkflow string) {
	t.Helper()
	var claims int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_claims WHERE project=? AND run_id=?`, old.Project, old.RunID).Scan(&claims); err != nil || claims != 0 {
		t.Fatal("old occupancy retained", claims, err)
	}
	current, err := r.QueryCurrentWorkflow(t.Context(), old.Project, old.Task)
	if err != nil || current.ID != currentWorkflow {
		t.Fatal("late result changed new workflow", current, err)
	}
}
