package flow

import (
	"context"
	"crypto/sha256"
	"testing"
)

func TestConflictRepairFixedCandidateKeepsReviewAndPublishFences(t *testing.T) {
	for _, action := range []ConflictRepairAction{ConflictOriginalImplementer, ConflictIsolatedFixer} {
		t.Run(string(action), func(t *testing.T) { testConflictRepairCandidate(t, action) })
	}
}

func testConflictRepairCandidate(t *testing.T, action ConflictRepairAction) {
	r, c := repairFixture(t, action)
	c = repairAssignment(t, r, c)
	receipt, err := r.ApplyConflictRepair(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	settleConflictRepairFinalizer(t, r, c, receipt)
	assertConflictRepairInputs(t, r, c, receipt)
	runtime, err := r.QueryRuntime(context.Background(), c.Project, c.Goal)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Tasks[c.Task] == TaskSucceeded || runtime.Snapshot.Nodes[receipt.Nodes[5]].State != NodeParked {
		t.Fatal("repair authorization bypassed review/publish")
	}
	// Target reservation remains owned by the historical conflict until the
	// effect-aware settlement API releases it. Do not bypass that next owner.
	next, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "next"})
	if err != nil || next.Request != nil {
		t.Fatal("unsettled target reservation bypassed", next, err)
	}
	assertFixedRepairReenters(t, r, c)
}

func settleConflictRepairFinalizer(t *testing.T, r Root, c ConflictRepairCommand, receipt ConflictRepairReceipt) {
	t.Helper()
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "fix", ReplayClass: ReplaySideEffectFree})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	result := successResult(*claim.Request)
	result.CommandID, result.ResultID = "fixed-result", "fixed-result"
	result.Outcome = string(DevelopmentSubmitted)
	payload := []byte(`{"submission":"sealed"}`)
	result.Outputs = []ArtifactOutput{{Port: "submission", Type: "flow.development.implementation_submission", Payload: payload, Digest: sha256.Sum256(payload)}}
	plan, err := r.PlanDevelopment(context.Background(), result)
	if err != nil {
		t.Fatal(err)
	}
	settled, err := r.SettleDevelopment(context.Background(), result, DevelopmentExpansionApplication{Plan: plan})
	if err != nil {
		t.Fatal(err)
	}
	if settled.Artifacts["submission"].ProducerRun != claim.Request.RunID {
		t.Fatal("submission lost producer")
	}
	finalizer, err := r.Claim(context.Background(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "finalize", ReplayClass: ReplaySideEffectFree})
	if err != nil || finalizer.Request == nil || finalizer.Request.Node != receipt.Nodes[1] {
		t.Fatal("finalizer not admitted", finalizer, err)
	}
	final := developmentStageResult(*finalizer.Request, DevelopmentFinalize, DevelopmentFinalized, "finalized-result")
	if _, err = r.SettleDevelopment(context.Background(), final, developmentApplication(t, r, final)); err != nil {
		t.Fatal(err)
	}
}
