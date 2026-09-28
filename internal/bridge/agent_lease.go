package bridge

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// Keep the claim alive while Studio owns execution. Flow consumes the returned
// terminal command after this adapter exits; no Bridge callback settles the Run.
func withAgentClaimLease(ctx context.Context, q flow.ExecutionRequest, interval time.Duration, renew func(context.Context, flow.RenewLeaseCommand) (flow.LeaseReceipt, error), work func(context.Context) (flow.SettleCommand, error)) (flow.SettleCommand, error) {
	execution, cancelExecution := context.WithCancel(ctx)
	defer cancelExecution()
	lifetime, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	sequence := uint64(0)
	leaseOwner := rand.Text()
	refresh := func() error {
		sequence++
		call, cancel := context.WithTimeout(lifetime, interval)
		defer cancel()
		_, err := renew(call, flow.RenewLeaseCommand{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, CommandID: fmt.Sprintf("agent-lease-%s-%s-%d", q.RunID, leaseOwner, sequence)})
		return err
	}
	if err := refresh(); err != nil {
		cancelExecution()
		command, workErr := work(execution)
		return command, errors.Join(workErr, err)
	}
	finished := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-lifetime.Done():
				finished <- nil
				return
			case <-ticker.C:
				if err := refresh(); err != nil {
					if lifetime.Err() != nil {
						finished <- nil
						return
					}
					cancelExecution()
					finished <- err
					return
				}
			}
		}
	}()
	command, err := work(execution)
	stop()
	renewalErr := <-finished
	return command, errors.Join(err, renewalErr)
}
