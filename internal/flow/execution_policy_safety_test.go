package flow

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"
)

func policyAdmissionForTest(t *testing.T, r Root, project ProjectKey, want string) ExecutionPolicyReceipt {
	t.Helper()
	var policy ExecutionPolicyReceipt
	err := r.store.write(context.Background(), func(tx *sql.Tx) error {
		var reason string
		var err error
		policy, reason, err = executionPolicyAdmission(context.Background(), tx, project)
		if err == nil && reason != want {
			t.Fatalf("admission reason %q, want %q", reason, want)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func TestExecutionPolicyShrinkPreservesRunsAndReservations(t *testing.T) {
	r, b := previewFixture(t)
	ctx := context.Background()
	caller, c := policyFixture()
	policyAdmissionForTest(t, r, b.Project, "execution_policy_required")
	first, err := r.UpdateExecutionPolicy(ctx, caller, c)
	if err != nil {
		t.Fatal(err)
	}
	pinned := policyAdmissionForTest(t, r, b.Project, "")
	other := otherScopeGoal().Bundle
	if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, b.Project)
	claims := []ClaimCommand{{Project: b.Project, Goal: b.ID, CommandID: "claim-a"}, {Project: b.Project, Goal: other.ID, CommandID: "claim-b"}}
	for _, claim := range claims {
		receipt, err := r.Claim(ctx, claim)
		if err != nil || receipt.Request == nil {
			t.Fatal(receipt, err)
		}
	}
	policyAdmissionForTest(t, r, b.Project, "capacity_wait")
	c.CommandID, c.ExpectedRevision, c.Limits.Concurrency = "shrink", 1, 1
	c.Limits.Budget.InputTokens = policyValue(0)
	before := policyOwnedRows(t, r)
	second, err := r.UpdateExecutionPolicy(ctx, caller, c)
	if err != nil {
		t.Fatal(err)
	}
	if after := policyOwnedRows(t, r); !reflect.DeepEqual(before, after) {
		t.Fatal("settings rewrote existing execution", before, after)
	}
	if !reflect.DeepEqual(first, pinned) {
		t.Fatal("pinned policy mutated")
	}
	policyAdmissionForTest(t, r, b.Project, "execution_budget_exhausted")
	expired := time.Now().Add(2 * time.Minute)
	r.store.runtime.policy.Now = func() time.Time { return expired }
	if err = r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	assertPolicyReopen(t, r, caller, c, second)
}

func assertPolicyReopen(t *testing.T, r Root, caller ExecutionPolicyCaller, c UpdateExecutionPolicyCommand, second ExecutionPolicyReceipt) {
	t.Helper()
	ctx := context.Background()
	before := policyOwnedRows(t, r)
	reopened := reopenScopeStore(t, r)
	got, err := reopened.QueryExecutionPolicy(ctx, caller, c.Project, 0)
	if err != nil || !reflect.DeepEqual(got, second) {
		t.Fatal(got, err)
	}
	replay, err := reopened.UpdateExecutionPolicy(ctx, caller, c)
	if err != nil || !reflect.DeepEqual(replay, second) {
		t.Fatal(replay, err)
	}
	if err = reopened.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	policyAdmissionForTest(t, reopened, c.Project, "execution_budget_exhausted")
	if after := policyOwnedRows(t, reopened); !reflect.DeepEqual(before, after) {
		t.Fatal("reopen rewrote quarantined ownership")
	}
}

func policyOwnedRows(t *testing.T, r Root) map[string][]string {
	t.Helper()
	out := make(map[string][]string)
	for _, query := range []string{
		`SELECT json_array(project,id,state,hex(fixed_inputs),hex(fixed_policy)) FROM flow_runs ORDER BY project,id`,
		`SELECT json_array(slot,project,run_id,state) FROM flow_slots ORDER BY slot`,
		`SELECT hex(result_identity) FROM flow_receipts WHERE command_id IN ('claim-a','claim-b') ORDER BY command_id`,
	} {
		rows, err := r.store.db.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var value string
			if err = rows.Scan(&value); err != nil {
				t.Fatal(err)
			}
			out[query] = append(out[query], value)
		}
		if err = rows.Err(); err != nil {
			t.Fatal(err)
		}
		if err = rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestExecutionPolicyAtomicRollback(t *testing.T) {
	r, _ := previewFixture(t)
	caller, c := policyFixture()
	ctx := context.Background()
	if _, err := r.store.db.Exec(`CREATE TRIGGER reject_policy_receipt BEFORE INSERT ON flow_receipts WHEN NEW.command_id='policy' BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	before := queryCounts(t, r)
	if _, err := r.UpdateExecutionPolicy(ctx, caller, c); err == nil {
		t.Fatal("injected commit succeeded")
	}
	active, err := r.QueryExecutionPolicy(ctx, caller, c.Project, 0)
	if err != nil || active.Revision != 0 || before != queryCounts(t, r) {
		t.Fatal(active, err)
	}
	if _, err = r.store.db.Exec(`DROP TRIGGER reject_policy_receipt`); err != nil {
		t.Fatal(err)
	}
	if _, err = r.UpdateExecutionPolicy(ctx, caller, c); err != nil {
		t.Fatal(err)
	}
}

func TestExecutionPolicyConcurrentCAS(t *testing.T) {
	for _, same := range []bool{true, false} {
		r, _ := previewFixture(t)
		caller, c := policyFixture()
		other := c
		if !same {
			other.CommandID = "competing"
		}
		results := make(chan error, 2)
		for _, command := range []UpdateExecutionPolicyCommand{c, other} {
			go func() { _, err := r.UpdateExecutionPolicy(context.Background(), caller, command); results <- err }()
		}
		accepted, stale := 0, 0
		for range 2 {
			err := <-results
			if err == nil {
				accepted++
			} else if errors.Is(err, ErrExecutionPolicyStale) {
				stale++
			} else {
				t.Error(err)
			}
		}
		if same && accepted != 2 || !same && (accepted != 1 || stale != 1) {
			t.Fatal(accepted, stale)
		}
	}
}

func TestExecutionPolicyRevocationAndDetachedQuery(t *testing.T) {
	r, _ := previewFixture(t)
	caller, c := policyFixture()
	ctx := context.Background()
	first, err := r.UpdateExecutionPolicy(ctx, caller, c)
	if err != nil {
		t.Fatal(err)
	}
	revoked := caller
	revoked.Operator = false
	if _, err = r.UpdateExecutionPolicy(ctx, revoked, c); !errors.Is(err, ErrExecutionPolicyAuthority) {
		t.Fatal(err)
	}
	if _, err = r.QueryExecutionPolicy(ctx, revoked, c.Project, 1); !errors.Is(err, ErrExecutionPolicyAuthority) {
		t.Fatal(err)
	}
	foreign := caller
	foreign.Principal = "another-operator"
	if _, err = r.UpdateExecutionPolicy(ctx, foreign, c); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatal(err)
	}
	*first.Limits.Budget.InputTokens = 999
	active, err := r.QueryExecutionPolicy(ctx, caller, c.Project, 0)
	if err != nil || *active.Limits.Budget.InputTokens != 50 || active.Limits.Budget.OutputTokens != nil {
		t.Fatal(active, err)
	}
	r.Shutdown()
	if _, err = r.UpdateExecutionPolicy(ctx, caller, c); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatal(err)
	}
	if _, err = r.QueryExecutionPolicy(ctx, caller, c.Project, 0); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatal(err)
	}
}
