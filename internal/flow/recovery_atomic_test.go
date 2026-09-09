package flow

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestExpirySettlementRace(t *testing.T) {
	for i := 0; i < 12; i++ {
		r, q := settlementFixture(t)
		ctx := context.Background()
		// A result racing expiry may win until revocation commits.
		r.store.runtime.policy.Now = func() time.Time { return time.Now().Add(time.Hour) }
		var settleErr, recoverErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _, settleErr = r.Settle(ctx, successResult(q)) }()
		go func() { defer wg.Done(); recoverErr = r.Recover(ctx) }()
		wg.Wait()
		if recoverErr != nil {
			t.Fatal(recoverErr)
		}
		if settleErr != nil && !errors.Is(settleErr, ErrStaleRun) {
			t.Fatal(settleErr)
		}
		var state string
		if err := r.store.db.QueryRow("SELECT state FROM flow_runs WHERE id=?", q.RunID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		want := "succeeded"
		if settleErr != nil {
			want = "interrupted"
		}
		if state != want {
			t.Fatal(state, want)
		}
		if err := r.Recover(ctx); err != nil {
			t.Fatal(err)
		}
		if settleErr == nil {
			if _, err := r.Settle(ctx, successResult(q)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestRecoveryRollbackAndExhaustion(t *testing.T) {
	for _, action := range []ExhaustionAction{ExhaustedPark, ExhaustedFail} {
		t.Run(string(action), func(t *testing.T) {
			ctx := context.Background()
			path := storePath(t)
			db := fileDatabase(t, path)
			r, err := Open(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			b := validBundle()
			b.Tasks[0].Graph.Nodes[0].Policy = &RetryPolicy{Revision: 1, MaxRetries: 0, OnExhausted: action}
			if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "p", Bundle: b}); err != nil {
				t.Fatal(err)
			}
			policy := RuntimePolicy{Capacity: 1, LeaseDuration: time.Minute}
			if err = r.Initialize(ctx, policy); err != nil {
				t.Fatal(err)
			}
			approveClaimFixture(t, r, b.Project)
			c, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "c", ReplayClass: ReplaySideEffectFree})
			if err != nil || c.Request == nil {
				t.Fatal(c, err)
			}
			// A trigger injects transaction failure, not a replacement recovery path.
			if _, err = db.Exec("CREATE TRIGGER reject_recovery BEFORE INSERT ON flow_events BEGIN SELECT RAISE(ABORT,'injected'); END"); err != nil {
				t.Fatal(err)
			}
			if err = db.Close(); err != nil {
				t.Fatal(err)
			}
			db = fileDatabase(t, path)
			r, err = Open(ctx, db)
			if err != nil {
				t.Fatal(err)
			}
			assertRecoveryRollback(t, r, *c.Request, policy, action)
		})
	}
}

func assertRecoveryRollback(t *testing.T, r Root, q ExecutionRequest, policy RuntimePolicy, action ExhaustionAction) {
	t.Helper()
	ctx := context.Background()
	db := r.store.db
	var err error
	if err = r.Initialize(ctx, policy); err == nil {
		t.Fatal("recovery failure ignored")
	}
	var state string
	var epochs int
	if err = db.QueryRow("SELECT state FROM flow_runs WHERE id=?", q.RunID).Scan(&state); err != nil || state != "running" {
		t.Fatal(state, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM flow_epochs").Scan(&epochs); err != nil || epochs != 1 || r.store.runtime.epoch != 0 {
		t.Fatal(epochs, err)
	}
	if _, err = db.Exec("DROP TRIGGER reject_recovery"); err != nil {
		t.Fatal(err)
	}
	if err = r.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	var used int
	if err = db.QueryRow("SELECT state,retry_count FROM flow_nodes WHERE id=?", q.Node).Scan(&state, &used); err != nil {
		t.Fatal(err)
	}
	want := "parked"
	if action == ExhaustedFail {
		want = "failed"
	}
	if state != want || used != 0 {
		t.Fatal(state, used)
	}
	if err = r.Recover(ctx); err != nil {
		t.Fatal(err)
	}
}
