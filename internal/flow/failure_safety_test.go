package flow

import (
	"context"
	"testing"
)

func TestUnknownEffectQuarantinesAtomically(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	c.EffectState = "unknown"
	ctx := context.Background()
	if _, err := r.store.db.Exec("CREATE TRIGGER reject_failure BEFORE INSERT ON flow_receipts WHEN NEW.command_id='settle' BEGIN SELECT RAISE(ABORT,'injected'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Settle(ctx, c); err == nil {
		t.Fatal("expected rollback")
	}
	assertUnsettled(t, r, q)
	if _, err := r.store.db.Exec("DROP TRIGGER reject_failure"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_claims WHERE run_id=?", q.RunID).Scan(&state); err != nil || state != "quarantined" {
		t.Fatal(state, err)
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_artifacts").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	if _, err := r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
}

func TestFailurePolicyZeroBudget(t *testing.T) {
	for _, action := range []ExhaustionAction{ExhaustedPark, ExhaustedFail} {
		p := RetryPolicy{Revision: 1, OnExhausted: action}
		c := SettleCommand{Class: "retryable_failure", EffectState: "settled", ReplayClass: ReplaySideEffectFree}
		d, err := decideFailure(c, p, 0)
		if err != nil || d.Reason != "retry_exhausted" || d.RetryCount != 0 {
			t.Fatal(d, err)
		}
		c.Class = "budget_exhausted"
		d, err = decideFailure(c, p, 0)
		if err != nil || d.Node != NodeParked || d.Run != "suspended" || d.RetryCount != 0 {
			t.Fatal(d, err)
		}
	}
	if resumable(SettleCommand{Class: "parked", EffectState: "settled", ReplayClass: ReplaySideEffectFree}, "") {
		t.Fatal("missing checkpoint")
	}
	if resumable(SettleCommand{Class: "budget_exhausted", EffectState: "settled", ReplayClass: ReplaySideEffectFree, Checkpoint: []byte("c"), BudgetEvidence: "old"}, "old") {
		t.Fatal("reused approval")
	}
}
