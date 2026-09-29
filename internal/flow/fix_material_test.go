package flow

import (
	"context"
	"testing"
)

func seedProducer(t *testing.T, r Root, project ProjectKey) string {
	t.Helper()
	var id string
	if err := r.store.db.QueryRow(`SELECT producer_run_id FROM flow_artifacts WHERE project=? AND output_port='implementation'`, project).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestFixClaimAuthenticatesAcceptedReviewAndNewRound(t *testing.T) {
	b := developmentSettlementBundle()
	r, c := startDevelopmentSettlement(t, b)
	ctx := context.Background()
	triage, assignment := prepareCorrectionAssignment(t, r, c)
	accepted, err := r.SettleDevelopmentResult(ctx, assignment, triage.Expansion.Triage)
	if err != nil || accepted.Expansion == nil || len(accepted.Expansion.AddUnits) == 0 || accepted.Expansion.AddUnits[0].Round != 2 {
		t.Fatal("accepted triage assignment did not install the new round", accepted, err)
	}
	fix, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: b.ID, CommandID: "fix-claim"})
	if err != nil || fix.Request == nil {
		t.Fatal(fix, err)
	}
	got, err := r.ReadFixAssignment(ctx, *fix.Request)
	if err != nil || got.Mode != OriginalImplementerResume {
		t.Fatal(got, err)
	}
	assertFixSourceFence(t, r, c, *fix.Request)
}

func assertFixSourceFence(t *testing.T, r Root, c SettleCommand, q ExecutionRequest) {
	t.Helper()
	ctx := context.Background()
	// Deliberately bypass the immutable writer fence to inject corrupt stored authority.
	if _, err := r.store.db.Exec(`DROP TRIGGER flow_executions_no_update`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec(`UPDATE flow_executions SET fixed_inputs='{}' WHERE project=? AND id=?`, c.Project, c.RunID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadFixAssignment(ctx, q); err == nil {
		t.Fatal("unrelated implementation accepted")
	}
	forged := q
	forged.RunID = c.RunID
	if _, err := r.ReadFixAssignment(ctx, forged); err == nil {
		t.Fatal("forged claim accepted")
	}
}
