package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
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
	if _, err := r.SettleDevelopment(ctx, results[0], app); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("changed effect observation accepted: %v", err)
	}
	fresh := developmentApplication(t, r, results[0])
	if fresh.Plan.Identity != app.Plan.Identity {
		t.Fatal("observation-only replan changed expansion identity")
	}
	if _, err := r.SettleDevelopment(ctx, results[0], fresh); err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	if err := r.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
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
	if claim.Request.Node != NodeID(DevelopmentFinalize) {
		t.Fatalf("unknown branch replayed: %+v", claim.Request)
	}
}

func TestDevelopmentSiblingLateResultCannotSettleResumedRun(t *testing.T) {
	r, results := siblingDevelopmentFixture(t)
	ctx := context.Background()
	parked := results[1]
	parked.Class, parked.Outcome, parked.Outputs = "budget_exhausted", "", nil
	parked.ReplayClass = ReplaySideEffectFree
	parked.Checkpoint, parked.RemainingWork, parked.BudgetEvidence = []byte("checkpoint"), "remaining", "old-budget"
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
	current := developmentStageResult(*claim.Request, DevelopmentImplement, DevelopmentSubmitted, "resumed-result")
	if _, err := r.SettleDevelopment(ctx, current, developmentApplication(t, r, current)); err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: current.Project, Goal: "goal-id", CommandID: "after-review"})
	if err != nil || next.Request == nil || (next.Request.Node != NodeID(DevelopmentFinalize) && next.Request.Node != NodeID("sibling-"+string(DevelopmentFinalize))) {
		t.Fatalf("expected finalization before Prepare: %+v %v", next, err)
	}
}

func assertDevelopmentRunSlot(t *testing.T, r Root, run, want string) {
	t.Helper()
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_slots WHERE run_id=?", run).Scan(&state); err != nil || state != want {
		t.Fatalf("Run slot: %s, want %s: %v", state, want, err)
	}
}
