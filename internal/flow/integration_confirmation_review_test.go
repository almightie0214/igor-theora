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

func TestIntegrationConfirmationQuarantinesOutstandingCall(t *testing.T) {
	ctx := context.Background()
	r, c := confirmationFixture(t)
	route := CallRoute{Provider: "provider", Group: "quota", Account: "account", Model: "model"}
	if err := r.ConfigureCallRoute(ctx, route, CallLimits{Provider: 1, Group: 1, Account: 1, Model: 1}); err != nil {
		t.Fatal(err)
	}
	call, err := r.ReserveCall(ctx, ReserveCallCommand{Project: c.Project, CommandID: "reserve-call", RunID: c.Evidence.RunID, Epoch: c.Evidence.Epoch, ClaimToken: c.Evidence.ClaimToken, AgentRun: "agent", Invocation: "invocation", Dispatch: "dispatch", Route: route}, (ReserveCallCommand{Project: c.Project, CommandID: "reserve-call", RunID: c.Evidence.RunID, Epoch: c.Evidence.Epoch, ClaimToken: c.Evidence.ClaimToken, AgentRun: "agent", Invocation: "invocation", Dispatch: "dispatch", Route: route}).ExecutionClaim())
	if err != nil || call.ReservationID == "" {
		t.Fatal(call, err)
	}
	if _, err = r.ConfirmIntegration(ctx, c); err != nil {
		t.Fatal(err)
	}
	assertConfirmationState(t, r, c)
	var state string
	if err = r.store.db.QueryRow("SELECT COALESCE((SELECT state FROM flow_call_states WHERE reservation_id=?),'active')", call.ReservationID).Scan(&state); err != nil || state != "quarantined" {
		t.Fatal("call not quarantined", state, err)
	}
	if err = r.store.db.QueryRow("SELECT state FROM flow_slots WHERE project=? AND run_id=?", c.Project, c.Evidence.RunID).Scan(&state); err != nil || state != "quarantined" {
		t.Fatal(state, err)
	}
	assertConfirmationCallReconciliation(t, r, call)
}

func assertConfirmationCallReconciliation(t *testing.T, r Root, call CallReservationReceipt) {
	t.Helper()
	ctx := context.Background()
	var err error
	settlement := SettleCallCommand{CommandID: "late-call", Reservation: call, Outcome: CallTerminated, EvidenceRef: "termination"}
	if _, err = r.SettleCall(ctx, settlement); !errors.Is(err, ErrCallSettlement) {
		t.Fatal("ordinary release accepted", err)
	}
	var holds int
	if err = r.store.db.QueryRow("SELECT count(*) FROM flow_call_holds WHERE reservation_id=?", call.ReservationID).Scan(&holds); err != nil || holds != 4 {
		t.Fatal(holds, err)
	}
	settlement.CommandID = "reconcile-call"
	out, err := r.ReconcileCall(ctx, settlement)
	if err != nil || out.State != CallReleased || !out.Reconciled {
		t.Fatal(out, err)
	}
	if err = r.store.db.QueryRow("SELECT count(*) FROM flow_call_holds WHERE reservation_id=?", call.ReservationID).Scan(&holds); err != nil || holds != 0 {
		t.Fatal(holds, err)
	}
}
