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

func TestOperationContentionAuthenticatesEveryOwner(t *testing.T) {
	for _, mode := range []string{"unknown", "expired", "epoch", "token", "claim", "resources", "mixed-live-file", "mixed-static", "scope-ended"} {
		t.Run(mode, func(t *testing.T) {
			r, _, c := operationFixture(t)
			a := claimOperation(t, r, c)
			c.CommandID = "other"
			b := claimOperation(t, r, c)
			if err := r.ValidateExecutionProcessAvailable(t.Context(), b, "process-b", "repo"); err != nil {
				t.Fatal(err)
			}
			reserveOperation(t, r, a, "process-a", "repo")
			if err := protectContendedOperation(t, r, a, mode); err != nil {
				t.Fatal(err)
			}
			want := ErrOperationProtected
			if mode == "scope-ended" {
				want = ErrExecutionHeld
			}
			if err := r.ValidateExecutionProcessAvailable(t.Context(), b, "process-b", "repo"); !errors.Is(err, want) || errors.Is(err, ErrOperationContended) {
				t.Fatalf("invalid owner became wait/permission: %v", err)
			}
			if ok, err := r.ReserveExecutionOperation(t.Context(), b, "process-b", "repo"); ok || !errors.Is(err, want) {
				t.Fatal(ok, err)
			}
			var count int
			if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_operations WHERE run_id=?`, b.RunID).Scan(&count); err != nil || count != 0 {
				t.Fatal(count, err)
			}
		})
	}
}

func protectContendedOperation(t *testing.T, r Root, a ExecutionRequest, mode string) error {
	t.Helper()
	var err error
	switch mode {
	case "unknown":
		err = r.SettleExecutionOperation(t.Context(), a, "process-a", false)
	case "expired":
		r.store.runtime.deadlines[a.RunID] = r.store.runtime.policy.Now()
	case "epoch":
		_, err = r.store.db.Exec(`UPDATE flow_execution_operations SET claim=json_set(claim,'$.Epoch',999) WHERE run_id=?`, a.RunID)
	case "token":
		_, err = r.store.db.Exec(`UPDATE flow_claims SET claim_token='taken-over' WHERE run_id=?`, a.RunID)
	case "claim":
		_, err = r.store.db.Exec(`UPDATE flow_execution_operations SET claim=json_set(claim,'$.Task','forged') WHERE run_id=?`, a.RunID)
	case "resources":
		_, err = r.store.db.Exec(`UPDATE flow_execution_resources SET resources='{}' WHERE run_id=?`, a.RunID)
	case "mixed-live-file":
		err = r.ReleaseExecutionOperationResources(t.Context(), releaseOperationCommand(a, "process-a", "repo"))
		if err == nil {
			reserveOperation(t, r, a, "file-live", "repo")
		}
	case "mixed-static":
		_, err = r.store.db.Exec(`UPDATE flow_execution_resources SET resources=json_set(resources,'$.EffectKeys',json('["repo"]')) WHERE run_id=?`, a.RunID)
	case "scope-ended":
		_, err = r.store.db.Exec(`UPDATE flow_execution_scopes SET approval=json_set(approval,'$.Active',json('false'))`)
	}
	return err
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
	if err := r.ValidateExecutionProcessAvailable(t.Context(), q, "process-first", "repo"); !errors.Is(err, ErrOperationProtected) {
		t.Fatal("self unknown escaped", err)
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
	r.store.runtime.deadlines[b.RunID] = r.store.runtime.policy.Now()
	if err := r.ValidateExecutionProcessAvailable(t.Context(), a, "process-a", "repo"); !errors.Is(err, ErrOperationProtected) {
		t.Fatal("stale static owner became wait", err)
	}
}

func TestOperationUnknownRemoteFenceKeepsIndependentFileAvailable(t *testing.T) {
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
	if err := r.ValidateExecutionProcessAvailable(t.Context(), other, "process-next", "repo"); !errors.Is(err, ErrOperationProtected) {
		t.Fatal(err)
	}
	reserveOperation(t, r, other, "file-next", "repo")
}
