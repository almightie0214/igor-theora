package bridge

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// claimSettlement serializes only this claim's final settlement and renewal.
// Mark completion under the same lock as Flow.Settle: a queued renewal then
// observes completion instead of interpreting the released claim as lost authority.
// Failed settlements do not close renewal; genuine renewal errors remain visible.
type claimSettlement struct {
	mu        sync.Mutex
	completed bool
}

func (s *claimSettlement) settle(ctx context.Context, root flow.Root, command flow.SettleCommand) (flow.SettleReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := root.ObserveExecution(ctx, command); err != nil {
		return flow.SettleReceipt{}, err
	}
	receipt, err := root.AcceptExecution(ctx, command)
	if err == nil {
		s.completed = true
	}
	return receipt, err
}

func (s *claimSettlement) cancelTask(ctx context.Context, root flow.Root, command flow.SettleCommand) (flow.SettleReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	receipt, _, err := root.SettleTaskCancellation(ctx, command, "account unavailable")
	if err == nil {
		s.completed = true
	}
	return receipt, err
}

// Keep the claim alive independently of caller cancellation: cancellation stops
// execution, but durable effect/result settlement still needs the original fence.
// The renewal worker is always joined before the Run leaves runtime ownership.
func withAgentClaimLease(ctx context.Context, q flow.ExecutionRequest, interval time.Duration, renew func(context.Context, flow.RenewLeaseCommand) (flow.LeaseReceipt, error), work func(context.Context, *claimSettlement) (flow.SettleReceipt, error)) (flow.SettleReceipt, error) {
	execution, cancelExecution := context.WithCancel(ctx)
	defer cancelExecution()
	lifetime, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	settlement := &claimSettlement{}
	sequence := uint64(0)
	leaseOwner := rand.Text()
	refresh := func() error {
		settlement.mu.Lock()
		defer settlement.mu.Unlock()
		if settlement.completed {
			return nil
		}
		sequence++
		call, cancel := context.WithTimeout(lifetime, interval)
		defer cancel()
		_, err := renew(call, flow.RenewLeaseCommand{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, CommandID: fmt.Sprintf("agent-lease-%s-%s-%d", q.RunID, leaseOwner, sequence)})
		return err
	}
	if err := refresh(); err != nil {
		cancelExecution()
		receipt, workErr := work(execution, settlement)
		return receipt, errors.Join(workErr, err)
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
	receipt, err := work(execution, settlement)
	stop()
	renewalErr := <-finished
	return receipt, errors.Join(err, renewalErr)
}
