package flow

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestDispatchLeaseRestartKeepsResumedExecutorLive(t *testing.T) {
	ctx := context.Background()
	r, original, db, policy := callWaitFixture(t)
	// The old wave renews once before its executor waits for an account.
	if err := r.holdDispatchLease(original)(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.Initialize(ctx, policy); err != nil {
		t.Fatal(err)
	}
	batch, err := reopened.DispatchProjectReady(ctx, ProjectClaimCommand{Project: original.Project, CommandID: "resume-wave"}, 1, func(ctx context.Context, q ExecutionRequest) (SettleReceipt, error) {
		if err := ctx.Err(); err != nil {
			return SettleReceipt{}, err
		}
		assertTransferredClaim(t, original, q)
		return reopened.Settle(ctx, successResult(q))
	})
	if err != nil || len(batch.Runs) != 1 {
		t.Fatal("missing resumed dispatch", batch, err)
	}
	batch.Wait()
	result := <-batch.Runs[0].Done
	if result.Err != nil || result.Receipt.RunID != original.RunID {
		t.Fatal("resumed lease collided with the old owner's renewal", result)
	}
}

func TestDispatchLeaseFailureCancelsAndDrainsExecutor(t *testing.T) {
	r, b := resourceRuntime(t)
	if _, err := r.store.db.Exec(`CREATE TRIGGER reject_dispatch_lease BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE 'dispatch-lease-%' BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	batch, err := r.DispatchReady(context.Background(), DispatchCommand{Claim: ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "renew-failure"}, Concurrency: 1}, func(ctx context.Context, q ExecutionRequest) (SettleReceipt, error) {
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Error("executor received live context after failed handoff")
		}
		c := successResult(q)
		c.Class, c.Outcome, c.Outputs = "parked", "", nil
		c.RemainingWork = "reconcile failed handoff"
		return r.Settle(context.WithoutCancel(ctx), c)
	})
	if err != nil {
		t.Fatal(err)
	}
	batch.Wait()
	result := <-batch.Runs[0].Done
	if result.Err == nil || result.Receipt.RunID != batch.Runs[0].Request.RunID {
		t.Fatalf("lost renewal failure/settlement: %+v", result)
	}
}

func TestDispatchLeaseSurvivesSlowAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, b := resourceRuntime(t)
		calls := 0
		claim := func(ctx context.Context, c ClaimCommand) (ClaimReceipt, error) {
			calls++
			if calls == 2 {
				time.Sleep(2*time.Minute + time.Second)
				if err := r.Recover(ctx); err != nil {
					t.Fatal(err)
				}
			}
			return r.Claim(ctx, c)
		}
		started := time.Now()
		batch, err := r.dispatchReady(context.Background(), DispatchCommand{Claim: ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "slow-wave"}, Concurrency: 2}, func(ctx context.Context, q ExecutionRequest) (SettleReceipt, error) {
			if time.Since(started) < 2*time.Minute {
				t.Error("executed before wave admission completed")
			}
			_, err := r.RenewLease(ctx, RenewLeaseCommand{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, CommandID: "executor-" + q.RunID})
			if err != nil {
				return SettleReceipt{}, err
			}
			c := successResult(q)
			c.CommandID, c.ResultID = "result-"+q.RunID, "result-"+q.RunID
			if q.Node == "n-b" {
				c.Outcome, c.Outputs = "done", nil
			}
			return r.Settle(ctx, c)
		}, claim)
		if err != nil {
			t.Fatal(err)
		}
		batch.Wait()
		if len(batch.Runs) != 2 {
			t.Fatalf("runs: %d", len(batch.Runs))
		}
		for _, run := range batch.Runs {
			if result := <-run.Done; result.Err != nil || result.Receipt.RunID != run.Request.RunID {
				t.Fatalf("lease lost during admission: %+v", result)
			}
		}
	})
}
