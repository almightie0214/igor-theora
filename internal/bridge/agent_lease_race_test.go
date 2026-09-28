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
	renew := func(ctx context.Context, c flow.RenewLeaseCommand) (flow.LeaseReceipt, error) {
		return rt.root.flow.RenewLease(ctx, c)
	}
	command, err := withAgentClaimLease(ctx, q, 10*time.Millisecond, renew, func(ctx context.Context) (flow.SettleCommand, error) {
		// Keep renewal live until Studio returns its terminal command.
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
		return fakeResult(q), nil
	})
	if err != nil || command.RunID != q.RunID {
		t.Fatalf("terminal command became failure: %+v %v", command, err)
	}
}
