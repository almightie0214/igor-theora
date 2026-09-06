package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestAgentLeaseSettlementRace(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	harnessPublish(t, rt.root.flow)
	q := harnessClaim(t, rt.root.flow, "race-claim")
	settled := make(chan struct{})
	renew := func(ctx context.Context, c flow.RenewLeaseCommand) (flow.LeaseReceipt, error) {
		return rt.root.flow.RenewLease(ctx, c)
	}
	receipt, err := withAgentClaimLease(ctx, q, 10*time.Millisecond, renew, func(ctx context.Context, settlement *claimSettlement) (flow.SettleReceipt, error) {
		r, err := settlement.settle(ctx, rt.root.flow, fakeResult(q))
		close(settled)
		if err != nil {
			return r, err
		}
		// Force renewal after the real settlement, before work returns.
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
		return r, nil
	})
	<-settled
	if err != nil || receipt.RunID != q.RunID {
		t.Fatalf("successful settlement became failure: %+v %v", receipt, err)
	}
}
