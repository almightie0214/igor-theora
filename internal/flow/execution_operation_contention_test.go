package flow

import (
	"errors"
	"testing"
)

func TestProcessLiveContentionWaitsThenReservesOnce(t *testing.T) {
	r, _, c := operationFixture(t)
	a := claimOperation(t, r, c)
	c.CommandID = "other-process"
	b := claimOperation(t, r, c)
	if err := r.ValidateExecutionProcessAvailable(t.Context(), b, "process-b", "repo"); err != nil {
		t.Fatal(err)
	}
	reserveOperation(t, r, a, "process-a", "repo")
	if ok, err := r.ReserveExecutionOperation(t.Context(), b, "process-b", "repo"); ok || err != nil {
		t.Fatalf("live owner must wait without protected failure: acquired=%v err=%v", ok, err)
	}
	if err := r.SettleExecutionOperation(t.Context(), a, "process-a", true); err != nil {
		t.Fatal(err)
	}
	reserveOperation(t, r, b, "process-b", "repo")
	if ok, err := r.ReserveExecutionOperation(t.Context(), b, "process-b", "repo"); ok || !errors.Is(err, ErrOperationReplayed) {
		t.Fatalf("reservation replay dispatched: %v %v", ok, err)
	}
}

func TestOperationLiveOccupancySurvivesHistoricalChanges(t *testing.T) {
	for _, mode := range []string{"claim", "resources", "authority-ended"} {
		t.Run(mode, func(t *testing.T) {
			r, _, c := operationFixture(t)
			a := claimOperation(t, r, c)
			c.CommandID = "other"
			b := claimOperation(t, r, c)
			reserveOperation(t, r, a, "process-a", "repo")
			var err error
			switch mode {
			case "claim":
				_, err = r.store.db.Exec("UPDATE flow_execution_operations SET claim=json_set(claim,'$.Task','forged') WHERE project=? AND run_id=?", a.Project, a.RunID)
			case "resources":
				_, err = r.store.db.Exec("UPDATE flow_execution_resources SET resources='{}' WHERE project=? AND run_id=?", a.Project, a.RunID)
			case "authority-ended":
				_, err = r.store.db.Exec("UPDATE flow_work_progress SET state='pending' WHERE project=? AND current_execution=?", a.Project, a.RunID)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := r.ValidateExecutionProcessAvailable(t.Context(), b, "process-b", "repo"); !errors.Is(err, ErrOperationContended) {
				t.Fatal("live writer protection depended on historical authority", err)
			}
			if ok, err := r.ReserveExecutionOperation(t.Context(), b, "process-b", "repo"); ok || err != nil {
				t.Fatal("unjoined writer admitted a successor", ok, err)
			}
		})
	}
}
func TestOperationExactSelfAndSiblingAreDistinct(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-first", "repo")
	if err := r.ValidateExecutionProcessAvailable(t.Context(), q, "process-first", "repo"); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionProcessAvailable(t.Context(), q, "process-other", "repo"); !errors.Is(err, ErrOperationContended) {
		t.Fatal("sibling escaped hold", err)
	}
	if err := r.ValidateExecutionOperation(t.Context(), q, "process-first", "repo"); err != nil {
		t.Fatal(err)
	}
	if err := r.SettleExecutionOperation(t.Context(), q, "process-first", false); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, "process-first", "repo"); ok || !errors.Is(err, ErrOperationReplayed) {
		t.Fatal("joined unknown original call replayed", ok, err)
	}
}

func TestOperationLiveStaticHoldWaitsWithoutLosingProtection(t *testing.T) {
	r, _, c := operationFixture(t)
	a := claimOperation(t, r, c)
	c.CommandID = "static"
	c.Resources["n-b"] = ExecutionResources{EffectKeys: []string{"repo"}}
	b := claimOperation(t, r, c)
	if err := r.ValidateExecutionProcessAvailable(t.Context(), a, "process-a", "repo"); !errors.Is(err, ErrOperationContended) {
		t.Fatal(err)
	}
	if ok, err := r.ReserveExecutionOperation(t.Context(), a, "process-a", "repo"); ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := r.ReleaseExecutionResources(t.Context(), ExecutionClaim{Project: b.Project, RunID: b.RunID}); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionProcessAvailable(t.Context(), a, "process-a", "repo"); err != nil {
		t.Fatal("joined static writer retained occupancy", err)
	}
}

func TestOperationReleasedUnknownAllowsDistinctProcess(t *testing.T) {
	r, _, c := operationFixture(t)
	q := claimOperation(t, r, c)
	c.CommandID = "other"
	other := claimOperation(t, r, c)
	reserveOperation(t, r, q, "process-original", "repo")
	if err := r.ReleaseExecutionOperationResources(t.Context(), releaseOperationCommand(q, "process-original", "repo")); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionOperationAvailable(t.Context(), other, "repo"); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateExecutionProcessAvailable(t.Context(), other, "process-next", "repo"); err != nil {
		t.Fatal(err)
	}
	reserveOperation(t, r, other, "process-next", "repo")
}
