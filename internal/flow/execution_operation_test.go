package flow

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func operationFixture(t *testing.T) (Root, GoalBundle, ClaimCommand) {
	t.Helper()
	r, b := resourceRuntime(t)
	c := ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "operation-a", Resources: map[WorkID]ExecutionResources{
		"n-a": {WritePaths: []string{t.TempDir()}, OperationKeys: []string{"repo"}},
		"n-b": {WritePaths: []string{t.TempDir()}, OperationKeys: []string{"repo"}},
	}}
	return r, b, c
}

func claimOperation(t *testing.T, r Root, c ClaimCommand) ExecutionRequest {
	t.Helper()
	c = operationClaimScope(t, r, c)
	got, err := r.Claim(context.Background(), c)
	if err != nil || got.Request == nil {
		t.Fatalf("claim: %+v %v", got, err)
	}
	return *got.Request
}
func operationClaimScope(t *testing.T, r Root, c ClaimCommand) ClaimCommand {
	t.Helper()
	bundle, err := r.QueryBundle(t.Context(), c.Project, c.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	resources := make(map[WorkID]ExecutionResources)
	for _, task := range bundle.Tasks {
		for _, unit := range task.Workflow.Units {
			if scope, ok := c.Resources[unit.ID]; ok {
				resources[unit.ID] = scope
			} else if scope, ok := c.Resources[unit.AuthoredWork]; ok {
				resources[unit.ID] = scope
			}
		}
	}
	if c.Resources != nil {
		c.Resources = resources
	}
	return c
}

func TestExecutionOperationParallelRunsSerializeEffects(t *testing.T) {
	ctx := context.Background()
	r, _, c := operationFixture(t)
	a := claimOperation(t, r, c)
	c.CommandID = "operation-b"
	b := claimOperation(t, r, c)
	var acquired [2]bool
	var errs [2]error
	var wg sync.WaitGroup
	for i, q := range []ExecutionRequest{a, b} {
		wg.Add(1)
		go func(i int, q ExecutionRequest) {
			defer wg.Done()
			acquired[i], errs[i] = r.ReserveExecutionOperation(ctx, q, "git", "repo")
		}(i, q)
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || acquired[0] == acquired[1] {
		t.Fatalf("shared effect admitted twice or neither: %v %v", acquired, errs)
	}
	winner, loser := a, b
	if acquired[1] {
		winner, loser = b, a
	}
	if err := r.ReleaseExecutionResources(ctx, ExecutionClaim{Project: winner.Project, RunID: winner.RunID}); err == nil {
		t.Fatal("execution release erased active operation")
	}
	if err := r.SettleExecutionOperation(ctx, winner, "git", true); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.ReserveExecutionOperation(ctx, winner, "git", "repo"); ok || !errors.Is(err, ErrOperationReplayed) {
		t.Fatal("settled operation dispatched again", ok, err)
	}
	if ok, err := r.ReserveExecutionOperation(ctx, loser, "git", "repo"); !ok || err != nil {
		t.Fatal("settled operation kept sibling blocked", ok, err)
	}
	if err := r.SettleExecutionOperation(ctx, winner, "git", true); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.ReserveExecutionOperation(ctx, winner, "late", "repo"); ok || err != nil {
		t.Fatal("late settlement released successor", ok, err)
	}
}

func TestExecutionOperationProtectsAlreadyClaimedWriter(t *testing.T) {
	ctx := context.Background()
	r, _, c := operationFixture(t)
	a := claimOperation(t, r, c)
	c.CommandID = "operation-b"
	b := claimOperation(t, r, c)
	if ok, err := r.ReserveExecutionOperation(ctx, a, "process-a", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.ValidateExecutionOperationAvailable(ctx, b, "repo"); !errors.Is(err, ErrOperationContended) {
		t.Fatal("already claimed sibling escaped operation protection", err)
	}
	if err := r.SettleExecutionOperation(ctx, a, "process-a", true); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionOperationAvailable(ctx, b, "repo"); err != nil {
		t.Fatal("settled operation kept sibling blocked", err)
	}
	if ok, err := r.ReserveExecutionOperation(ctx, b, "process-b", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.ValidateExecutionOperationAvailable(ctx, a, "repo"); !errors.Is(err, ErrOperationContended) {
		t.Fatal("process reservation did not block existing writer", err)
	}
	if err := r.SettleExecutionOperation(ctx, b, "process-b", true); err != nil {
		t.Fatal(err)
	}
}

func TestExecutionOperationRejectsDamagedResourceEvidence(t *testing.T) {
	ctx := context.Background()
	r, _, c := operationFixture(t)
	a := claimOperation(t, r, c)
	c.CommandID = "operation-b"
	b := claimOperation(t, r, c)
	reserveOperation(t, r, a, "writer", "repo")
	if _, err := r.store.db.Exec(`UPDATE flow_execution_resources SET resources='{' WHERE project=? AND run_id=?`, a.Project, a.RunID); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionOperationAvailable(ctx, b, "repo"); err == nil {
		t.Fatal("damaged resource evidence failed open")
	}
}

func TestExecutionOperationUnknownSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	r, _, c := operationFixture(t)
	a := claimOperation(t, r, c)
	if ok, err := r.ReserveExecutionOperation(ctx, a, "git", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(ctx, a, "git", false); err != nil {
		t.Fatal(err)
	}
	if err := r.SettleExecutionOperation(ctx, a, "git", true); err == nil {
		t.Fatal("unknown was promoted to settled")
	}
	result := successResult(a)
	result.EffectState = "unknown"
	if _, err := r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, r.store.db)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.Initialize(ctx, RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	c.CommandID = "sibling-after-restart"
	approveClaimFixture(t, reopened, a.Project)
	next := claimOperation(t, reopened, c)
	reserveOperation(t, reopened, next, "new-operation", "repo")
	if source := readOperationSource(t, reopened, a, "git"); source.Operation.State != "unknown" {
		t.Fatal("unknown history changed")
	}
	forged := a
	forged.WorkUnit = "different"
	if err := reopened.SettleExecutionOperation(ctx, forged, "git", false); err == nil {
		t.Fatal("foreign settlement accepted")
	}
}

func TestExecutionOperationConflictsWithWholeRunHold(t *testing.T) {
	ctx := context.Background()
	r, _, c := operationFixture(t)
	a := claimOperation(t, r, c)
	if ok, err := r.ReserveExecutionOperation(ctx, a, "git", "repo"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	c.CommandID = "static"
	c.Resources["n-b"] = ExecutionResources{EffectKeys: []string{"repo"}}
	blocked, err := r.Claim(ctx, operationClaimScope(t, r, c))
	if err != nil || blocked.Request != nil || blocked.Reason != "resource_wait" {
		t.Fatal("static hold ignored active operation", blocked, err)
	}
	if err := r.SettleExecutionOperation(ctx, a, "git", true); err != nil {
		t.Fatal(err)
	}
	c.CommandID = "static-after-release"
	b := claimOperation(t, r, c)
	if ok, err := r.ReserveExecutionOperation(ctx, a, "next", "repo"); ok || err != nil {
		t.Fatal("operation ignored static hold", ok, err)
	}
	if ok, err := r.ReserveExecutionOperation(ctx, b, "own", "repo"); !ok || err != nil {
		t.Fatal("own static authority was not usable", ok, err)
	}
}

func TestExecutionOperationExpiryAndClaimForgery(t *testing.T) {
	ctx := context.Background()
	r, _, c := operationFixture(t)
	a := claimOperation(t, r, c)
	if err := r.ValidateExecutionResources(ctx, a, ExecutionResources{EffectKeys: []string{"repo"}}); err == nil {
		t.Fatal("operation permission granted immediate effect authority")
	}
	if ok, err := r.ReserveExecutionOperation(ctx, a, "forged", "foreign"); err == nil || ok {
		t.Fatal("unapproved operation key accepted")
	}
	forged := a
	forged.Resources.OperationKeys = []string{"foreign"}
	if ok, err := r.ReserveExecutionOperation(ctx, forged, "forged", "foreign"); ok || err == nil {
		t.Fatal("modified claim resources accepted", ok, err)
	}
	r.store.writer.Lock()
	if _, err := r.store.db.Exec("UPDATE flow_work_progress SET state='pending' WHERE project=? AND current_execution=?", a.Project, a.RunID); err != nil {
		t.Fatal(err)
	}
	r.store.writer.Unlock()
	if ok, err := r.ReserveExecutionOperation(ctx, a, "expired", "repo"); ok || !errors.Is(err, ErrStaleRun) {
		t.Fatal("expired claim dispatched", ok, err)
	}
}
