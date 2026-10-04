package flow

import (
	"context"
	"testing"
)

func TestIntegrationConfirmationRecordsHistoryWithoutUndoingFailure(t *testing.T) {
	ctx := context.Background()
	r, c := confirmationFixture(t)
	result := SettleCommand{Project: c.Project, CommandID: "fatal", RunID: c.Evidence.RunID, ResultID: "fatal", Class: "fatal_failure", EffectState: "settled", ReplayClass: ReplayUnknown}
	if _, err := r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	before := integrationCurrentTaskEvidence(t, r, c.Project, "task-id")
	var original []byte
	if err := r.store.db.QueryRow("SELECT result FROM flow_execution_observations WHERE project=? AND run_id=?", c.Project, c.Evidence.RunID).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmIntegration(ctx, c); err != nil {
		t.Fatalf("failed projection accepted: %v", err)
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE project=? AND id='task-id'", c.Project).Scan(&state); err != nil || state != "failed" {
		t.Fatal(state, err)
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_settlements WHERE intent=?", c.Evidence.Intent).Scan(&count); err != nil || count != 1 {
		t.Fatal("original confirmation history missing", count, err)
	}
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_releases WHERE reservation=?", c.Evidence.Reservation).Scan(&count); err != nil || count != 0 {
		t.Fatal("historical confirmation released current failed round", count, err)
	}
	if after := integrationCurrentTaskEvidence(t, r, c.Project, "task-id"); after != before {
		t.Fatal("late confirmation rewrote failed business state")
	}
	var retained []byte
	if err := r.store.db.QueryRow("SELECT result FROM flow_execution_observations WHERE project=? AND run_id=?", c.Project, c.Evidence.RunID).Scan(&retained); err != nil || string(retained) != string(original) {
		t.Fatal("original fatal result changed", err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "after-fatal-confirmation"})
	if err != nil || next.Request != nil {
		t.Fatal("failed lineage must remain unclaimable", next, err)
	}
}
