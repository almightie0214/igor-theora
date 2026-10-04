package flow

import (
	"context"
	"reflect"
	"testing"
)

func TestDevelopmentSubmissionHandsWorkspaceToExactFinalizer(t *testing.T) {
	r, results := siblingDevelopmentFixture(t)
	ctx := context.Background()
	source := results[0]
	joinExecutionFixture(t, r, source.Project, source.RunID)
	receipt, err := r.SettleDevelopmentResult(ctx, source, "")
	if err != nil || receipt.Artifacts["submission"].ProducerRun != source.RunID {
		t.Fatal(receipt, err)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_development_handoffs WHERE project=? AND source_run=?`, source.Project, source.RunID), 1, "durable handoff missing")
	if runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: source.Project, RunID: source.RunID}) {
		t.Fatal("joined source retained physical ownership")
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?`, source.Project, source.RunID), 1, "source resource history was lost")
	other := results[1]
	other.Class, other.Outcome, other.Outputs, other.BudgetEvidence = "budget_exhausted", "", nil, "spent"
	if _, err = r.Settle(ctx, other); err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	if err = r.Initialize(ctx, RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, source.Project)
	finalizer := currentFixtureWork(t, r, ExecutionRequest{Project: source.Project, Goal: "goal-id", Task: "task-id"}, WorkID(DevelopmentFinalize))
	wrong := map[WorkID]ExecutionResources{finalizer: {WritePaths: []string{t.TempDir()}}}
	preview, err := r.PreviewExecutionScope(ctx, ScopePreviewRequest{Project: source.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}, Resources: map[GoalID]map[WorkID]ExecutionResources{"goal-id": wrong}})
	if err != nil || len(preview.ClaimCandidates) != 1 || preview.ClaimCandidates[0].WorkUnit != finalizer {
		t.Fatal("preview did not transfer the protected handoff", preview.ClaimCandidates, err)
	}
	claim, err := r.Claim(ctx, ClaimCommand{Project: source.Project, Goal: "goal-id", CommandID: "exact-finalizer", Resources: wrong})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != finalizer || claim.Request.Handoff == nil || claim.Request.Handoff.SourceRun != source.RunID {
		t.Fatal("exact finalizer did not consume handoff", claim, err)
	}
	assertHandoffScopePreserved(t, *claim.Request, wrong[finalizer])
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_development_handoffs WHERE project=? AND source_run=? AND claimed_run=?`, source.Project, source.RunID, claim.Request.RunID), 1, "claimed handoff lost finalizer binding")
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?`, source.Project, claim.Request.RunID), 1, "finalizer slot did not receive protection")
}

func assertHandoffScopePreserved(t *testing.T, q ExecutionRequest, configured ExecutionResources) {
	t.Helper()
	if !reflect.DeepEqual(q.Resources, q.Handoff.Resources) || reflect.DeepEqual(q.Resources, configured) {
		t.Fatal("configured scope replaced protected handoff", q.Resources)
	}
}

type countRow interface{ Scan(...any) error }

func assertCount(t *testing.T, row countRow, want int, message string) {
	t.Helper()
	var got int
	if err := row.Scan(&got); err != nil || got != want {
		t.Fatal(message, got, err)
	}
}
