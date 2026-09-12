package flow

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"
)

// holdDispatchLease owns only the pre-execution interval. Its handoff joins the
// renewal worker and performs one final refresh before invoking the executor;
// no admission renewal can race the executor's terminal settlement. Cancellation
// does not remove the obligation to hand off or reconcile an already held claim.
func (r Root) holdDispatchLease(q ExecutionRequest) func() error {
	r.store.writer.Lock()
	interval := max(r.store.runtime.policy.LeaseDuration/3, time.Nanosecond)
	r.store.writer.Unlock()
	stop := make(chan struct{})
	finished := make(chan error, 1)
	// A resumed Run keeps its ID but has a new epoch/token and renewal owner.
	leaseOwner := rand.Text()
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		sequence := uint64(0)
		renew := func() error {
			sequence++
			ctx, cancel := context.WithTimeout(context.Background(), interval)
			defer cancel()
			_, err := r.RenewLease(ctx, RenewLeaseCommand{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, CommandID: fmt.Sprintf("dispatch-lease-%s-%s-%d", q.RunID, leaseOwner, sequence)})
			return err
		}
		for {
			select {
			case <-stop:
				finished <- renew()
				return
			case <-ticker.C:
				if err := renew(); err != nil {
					finished <- err
					return
				}
			}
		}
	}()
	return func() error { close(stop); return <-finished }
}

func dispatchAfterLease(handoff func() error, execute func(context.Context, ExecutionRequest) (SettleReceipt, error)) func(context.Context, ExecutionRequest) (SettleReceipt, error) {
	return func(ctx context.Context, q ExecutionRequest) (SettleReceipt, error) {
		leaseErr := handoff()
		if leaseErr != nil {
			// The adapter must reconcile the original claim, not start new effects under
			// lost authority. As with execution renewal failure, pass a cancelled context.
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			ctx = cancelled
		}
		receipt, err := execute(ctx, q)
		return receipt, errors.Join(leaseErr, err)
	}
}
