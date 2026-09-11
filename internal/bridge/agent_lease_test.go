package bridge

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestAgentClaimLeaseRenewsBeyondOriginalDeadline(t *testing.T) {
	// Flow observations, renewal ticks and context deadlines share virtual time;
	// host scheduling and SQLite I/O must not consume a shortened lease budget.
	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		db, err := openDatabase(ctx, t.TempDir()+"/lease.sqlite3")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		root, err := flow.Open(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		if err := root.Initialize(ctx, flow.RuntimePolicy{Capacity: 1, LeaseDuration: flowClaimLeaseDuration}); err != nil {
			t.Fatal(err)
		}
		defer root.Shutdown()
		harnessPublish(t, root)
		q := harnessClaim(t, root, "lease-claim")
		claimedAt := time.Now()
		renewed := make(chan struct{}, 10)
		renew := func(ctx context.Context, c flow.RenewLeaseCommand) (flow.LeaseReceipt, error) {
			r, err := root.RenewLease(ctx, c)
			if err == nil {
				renewed <- struct{}{}
			}
			return r, err
		}
		_, err = withAgentClaimLease(ctx, q, flowClaimLeaseDuration/3, renew, func(ctx context.Context, _ *claimSettlement) (flow.SettleReceipt, error) {
			// The immediate renewal plus four ticks crosses the original deadline.
			for i := 0; i < 5; i++ {
				select {
				case <-renewed:
				case <-ctx.Done():
					return flow.SettleReceipt{}, ctx.Err()
				}
			}
			if elapsed := time.Since(claimedAt); elapsed <= flowClaimLeaseDuration {
				t.Fatalf("dispatch must cross original lease deadline: elapsed %v", elapsed)
			}
			route := flow.CallRoute{Provider: "provider", Group: "group", Account: "account", Model: "model"}
			if err := root.ConfigureCallRoute(ctx, route, flow.CallLimits{Provider: 1, Group: 1, Account: 1, Model: 1}); err != nil {
				return flow.SettleReceipt{}, err
			}
			reservation, err := root.ReserveCall(ctx, flow.ReserveCallCommand{Project: q.Project, CommandID: "later-call", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, AgentRun: "agent", Invocation: "invocation", Dispatch: "dispatch", Route: route}, (flow.ReserveCallCommand{Project: q.Project, CommandID: "later-call", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, AgentRun: "agent", Invocation: "invocation", Dispatch: "dispatch", Route: route}).ExecutionClaim())
			if err != nil {
				return flow.SettleReceipt{}, err
			}
			return flow.SettleReceipt{}, root.ValidateCallDispatch(ctx, reservation, (reservation).Binding.ExecutionClaim())
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func TestAgentClaimLeaseContinuesDuringCancelledSettlement(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	renewed := make(chan string, 20)
	renew := func(ctx context.Context, c flow.RenewLeaseCommand) (flow.LeaseReceipt, error) {
		if err := ctx.Err(); err != nil {
			return flow.LeaseReceipt{}, err
		}
		renewed <- c.CommandID
		return flow.LeaseReceipt{}, nil
	}
	_, err := withAgentClaimLease(ctx, flow.ExecutionRequest{RunID: "settling"}, time.Millisecond, renew, func(ctx context.Context, _ *claimSettlement) (flow.SettleReceipt, error) {
		first := <-renewed
		cancel()
		select {
		case next := <-renewed:
			if next == first {
				t.Error("replayed renewal does not extend lease")
			}
		case <-time.After(time.Second):
			t.Error("renewal stopped before settlement")
		}
		return flow.SettleReceipt{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAgentClaimLeaseFailureCancelsAndDrains(t *testing.T) {
	failure := errors.New("renewal failed")
	var calls atomic.Int64
	q := flow.ExecutionRequest{Project: "project", RunID: "run", Epoch: 7, ClaimToken: "token"}
	renew := func(ctx context.Context, c flow.RenewLeaseCommand) (flow.LeaseReceipt, error) {
		if c.Project != q.Project || c.RunID != q.RunID || c.Epoch != q.Epoch || c.ClaimToken != q.ClaimToken {
			t.Error("claim fence changed")
		}
		if calls.Add(1) > 1 {
			return flow.LeaseReceipt{}, failure
		}
		return flow.LeaseReceipt{}, nil
	}
	settled := false
	_, err := withAgentClaimLease(context.Background(), q, time.Millisecond, renew, func(ctx context.Context, _ *claimSettlement) (flow.SettleReceipt, error) {
		<-ctx.Done()
		persist := context.WithoutCancel(ctx)
		if persist.Err() != nil {
			t.Error("settlement cancelled")
		}
		settled = true
		return flow.SettleReceipt{RunID: q.RunID}, nil
	})
	if !errors.Is(err, failure) || !settled {
		t.Fatalf("failure/drain: %v %v", err, settled)
	}
	if calls.Load() != 2 {
		t.Fatal("renewal continued after failure")
	}
}
