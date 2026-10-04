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
		if err := r.store.db.QueryRow("SELECT state FROM flow_execution_records WHERE id=?", q.RunID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		want := "succeeded"
		if settleErr != nil {
			want = "running"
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
			b.Tasks[0].Workflow.Units[0].Policy = &RetryPolicy{Revision: 1, MaxRetries: 0, OnExhausted: action}
			if _, err = r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "p", Bundle: b}); err != nil {
				t.Fatal(err)
			}
			policy := RuntimePolicy{}
			if err = r.Initialize(ctx, policy); err != nil {
				t.Fatal(err)
			}
			approveClaimFixture(t, r, b.Project)
			c, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "c", ReplayClass: ReplaySideEffectFree})
			if err != nil || c.Request == nil {
				t.Fatal(c, err)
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
	if err := r.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, r, q.Project)
	if _, err := r.store.db.Exec("CREATE TRIGGER reject_recovery BEFORE INSERT ON flow_events BEGIN SELECT RAISE(ABORT,'injected'); END"); err != nil {
		t.Fatal(err)
	}
	claim := ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "takeover"}
	if _, err := r.Claim(ctx, claim); err == nil {
		t.Fatal("takeover failure ignored")
	}
	var current string
	var count int
	if err := r.store.db.QueryRow("SELECT current_execution FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?",q.Project,q.WorkflowRun,q.WorkUnit).Scan(&current);err!=nil||current!=q.RunID {
		t.Fatal("failed recovery replaced current execution",current,err)
	}
	if err:=r.store.db.QueryRow("SELECT count(*) FROM flow_executions WHERE project=?",q.Project).Scan(&count);err!=nil||count!=1||len(r.store.runtime.liveExecutions)!=0 {
		t.Fatal("failed recovery leaked execution or occupancy",count,err)
	}
	if _, err := r.store.db.Exec("DROP TRIGGER reject_recovery"); err != nil {
		t.Fatal(err)
	}
	next, err := r.Claim(ctx, claim)
	if err != nil || next.Request == nil || next.Request.RunID == q.RunID {
		t.Fatal(next, err)
	}
	var used int
	if err := r.store.db.QueryRow("SELECT retry_count FROM flow_work_progress WHERE id=?", q.WorkUnit).Scan(&used); err != nil || used != 0 {
		t.Fatal(used, err)
	}
}
