package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestDevelopmentSiblingUnknownEffectSurvivesExpansionAndReopen(t *testing.T) {
	r, results := siblingDevelopmentFixture(t)
	ctx := context.Background()
	app := developmentApplication(t, r, results[0])
	unknown := results[1]
	unknown.Class, unknown.EffectState, unknown.Outcome = "effect_unknown", "unknown", ""
	unknown.Outputs = nil
	sealed, err := r.Settle(ctx, unknown)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := r.SettleDevelopment(ctx, results[0], app)
	if err != nil || accepted.Expansion == nil || accepted.Expansion.Identity != app.Plan.Identity {
		t.Fatal("unrelated unknown effect changed source-owned expansion", accepted, err)
	}
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(ctx, RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, unknown.Project)
	before := developmentCounts(t, r)
	replay, err := r.Settle(ctx, unknown)
	if err != nil || !reflect.DeepEqual(sealed, replay) {
		t.Fatalf("unknown result replay: %+v %v", replay, err)
	}
	if _, err := r.SettleDevelopment(ctx, results[1], DevelopmentExpansionApplication{}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("late success overwrote unknown effect: %v", err)
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("late result changed effects or expansion evidence")
	}
	assertDevelopmentRunSlot(t, r, unknown.RunID, "quarantined")
	claim, err := r.Claim(ctx, ClaimCommand{Project: unknown.Project, Goal: "goal-id", CommandID: "independent-fix"})
	if err != nil || claim.Request == nil {
		t.Fatalf("independent branch blocked: %+v %v", claim, err)
	}
	assertFixtureAuthoredWork(t, r, *claim.Request, WorkID(DevelopmentFinalize))
}

func TestDevelopmentSiblingLateResultCannotSettleResumedRun(t *testing.T) {
	r, results := siblingDevelopmentFixture(t)
	ctx := context.Background()
	parked := results[1]
	parked.Class, parked.Outcome, parked.Outputs = "budget_exhausted", "", nil
	parked.ReplayClass = ReplaySideEffectFree
	parked.Checkpoint, parked.RemainingWork, parked.BudgetEvidence = []byte("checkpoint"), "remaining", "old-budget"
	joinExecutionFixture(t, r, parked.Project, parked.RunID)
	sealed, err := r.Settle(ctx, parked)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.SettleDevelopment(ctx, results[0], developmentApplication(t, r, results[0])); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ResumeParked(ctx, ResumeParkedCommand{Project: parked.Project, CommandID: "resume", ExpectedRun: parked.RunID, BudgetReference: "new-budget"}); err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: parked.Project, Goal: "goal-id", CommandID: "resumed"})
	if err == nil && claim.Request != nil && claim.Request.ContinuationRun != parked.RunID {
		assertFixtureAuthoredWork(t, r, *claim.Request, WorkID(DevelopmentFinalize))
		claim, err = r.Claim(ctx, ClaimCommand{Project: parked.Project, Goal: "goal-id", CommandID: "resumed-after-finalizer"})
	}
	if err != nil || claim.Request == nil {
		t.Fatalf("resume: %+v %v", claim, err)
	}
	assertContinuationBinding(t, *claim.Request, "checkpoint", "remaining", "new-budget")
	before := developmentCounts(t, r)
	if _, err := r.SettleDevelopment(ctx, results[1], DevelopmentExpansionApplication{}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("late success accepted: %v", err)
	}
	replay, err := r.Settle(ctx, parked)
	if err != nil || !reflect.DeepEqual(sealed, replay) {
		t.Fatalf("old suspension replay: %+v %v", replay, err)
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("old result changed current Run or graph")
	}
	assertDevelopmentRunSlot(t, r, claim.Request.RunID, "active")
	assertSiblingFinalizationAfterResume(t, r, *claim.Request)
}

func assertSiblingFinalizationAfterResume(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	current := developmentStageResult(q, DevelopmentImplement, DevelopmentSubmitted, "resumed-result")
	joinExecutionFixture(t, r, q.Project, q.RunID)
	if _, err := r.SettleDevelopment(ctx, current, developmentApplication(t, r, current)); err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: current.Project, Goal: "goal-id", CommandID: "after-review"})
	if err != nil || next.Request == nil {
		t.Fatalf("expected finalization before Prepare: %+v %v", next, err)
	}
	assertFixtureAuthoredWork(t, r, *next.Request, WorkID("sibling-"+string(DevelopmentFinalize)))
}

func assertDevelopmentRunSlot(t *testing.T, r Root, run, want string) {
	t.Helper()
	var project ProjectKey
	var observations int
	if err := r.store.db.QueryRow("SELECT project FROM flow_executions WHERE id=?", run).Scan(&project); err != nil {
		t.Fatal(err)
	}
	if want == "active" {
		if !runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: project, RunID: run}) {
			t.Fatal("execution lost its physical owner", run)
		}
		return
	}
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_execution_observations WHERE project=? AND run_id=?", project, run).Scan(&observations); err != nil || observations != 1 {
		t.Fatal("ended execution lost its exact observation", run, observations, err)
	}
}
