package flow

import (
	"context"
	"testing"
)

func TestFailureSettlement(t *testing.T) {
	r, q := settlementFixture(t)
	c := successResult(q)
	c.Class = "budget_exhausted"
	c.Outputs = nil
	c.Checkpoint = []byte("checkpoint")
	c.RemainingWork = "remaining"
	c.ReplayClass = ReplaySideEffectFree
	if _, err := r.Settle(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	var run, node string
	if err := r.store.db.QueryRow("SELECT state FROM flow_execution_records WHERE id=?", q.RunID).Scan(&run); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow("SELECT state FROM flow_work_progress WHERE id=?", q.WorkUnit).Scan(&node); err != nil {
		t.Fatal(err)
	}
	if run != "suspended" || node != "parked" {
		t.Fatalf("%s %s", run, node)
	}
}
