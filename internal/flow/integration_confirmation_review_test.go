package flow

import (
	"context"
	"errors"
	"testing"
)

func TestIntegrationConfirmationRejectsPropagatedFailure(t *testing.T) {
	ctx := context.Background()
	r, c := confirmationFixture(t)
	result := SettleCommand{Project: c.Project, CommandID: "fatal", RunID: c.Evidence.RunID, Epoch: c.Evidence.Epoch, ClaimToken: c.Evidence.ClaimToken, ResultID: "fatal", Class: "fatal_failure", EffectState: "settled", ReplayClass: ReplayUnknown}
	if _, err := r.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmIntegration(ctx, c); !errors.Is(err, ErrStaleRun) {
		t.Fatalf("failed projection accepted: %v", err)
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_tasks WHERE project=? AND id='task-id'", c.Project).Scan(&state); err != nil || state != "failed" {
		t.Fatal(state, err)
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_settlements WHERE intent=?", c.Evidence.Intent).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial settlement", count, err)
	}
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_releases WHERE reservation=?", c.Evidence.Reservation).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial release", count, err)
	}
	next, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: "goal-id", CommandID: "after-fatal-confirmation"})
	if err != nil || next.Request != nil {
		t.Fatal("failed lineage must remain unclaimable", next, err)
	}
}
