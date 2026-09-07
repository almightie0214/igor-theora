package flow

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sync"
)

// DispatchCommand bounds one ready-frontier admission wave, not provider calls.
// A new wave needs a new Claim.CommandID, including after capacity/resource wait.
// The executor must renew its claim and settle trusted effect/result evidence.
// Flow never infers effect termination from a returned error or cancellation.
type DispatchCommand struct {
	Claim       ClaimCommand
	Concurrency int
}

type DispatchResult struct {
	Receipt SettleReceipt
	Err     error
}

// DispatchedRun owns a private cancellation context and a single buffered result.
// Cancel requests execution stop; Done is delivered only after executor settlement.
type DispatchedRun struct {
	Request ExecutionRequest
	Cancel  context.CancelFunc
	Done    <-chan DispatchResult
}

type DispatchBatch struct {
	Runs   []DispatchedRun
	Reason string
	active sync.WaitGroup
}

func (b *DispatchBatch) Cancel() {
	for _, run := range b.Runs {
		run.Cancel()
	}
}

// Wait does not consume results. Callers must drain even a partially admitted
// batch returned together with an admission error before closing executor stores.
func (b *DispatchBatch) Wait() { b.active.Wait() }

// DispatchReady serially claims in Flow's deterministic order, then starts the
// admitted non-conflicting set concurrently outside transactions. It does not
// refill slots or schedule retries. Replayed receipts never authorize dispatch.
// Executor errors stay in that Run's result and do not cancel its siblings.
func (r Root) DispatchReady(ctx context.Context, c DispatchCommand, execute func(context.Context, ExecutionRequest) (SettleReceipt, error)) (*DispatchBatch, error) {
	return r.dispatchReady(ctx, c, execute, r.Claim)
}

func (r Root) dispatchReady(ctx context.Context, c DispatchCommand, execute func(context.Context, ExecutionRequest) (SettleReceipt, error), claimNext func(context.Context, ClaimCommand) (ClaimReceipt, error)) (*DispatchBatch, error) {
	batch := &DispatchBatch{}
	if c.Concurrency <= 0 || execute == nil {
		return batch, invalid(InvalidPolicy, "dispatch", "positive concurrency and executor required")
	}
	if err := validateCommandIdentity(c.Claim.Project, c.Claim.CommandID); err != nil {
		return batch, err
	}
	// Capture the full wave before dispatch so fast siblings cannot expose new
	// dependent Nodes during this admission pass. Partial claims remain owned.
	var handoffs []func() error
	defer func() {
		for i := range batch.Runs {
			batch.start(ctx, i, dispatchAfterLease(handoffs[i], execute))
		}
	}()
	identity := sha256.Sum256([]byte(c.Claim.CommandID))
	for i := 0; i < c.Concurrency; i++ {
		if err := ctx.Err(); err != nil {
			return batch, err
		}
		claim := c.Claim
		claim.CommandID = fmt.Sprintf("dispatch-%x-%d", identity, i)
		receipt, err := claimNext(ctx, claim)
		if err != nil {
			return batch, err
		}
		if receipt.Replayed {
			batch.Reason = "replayed"
			break
		}
		if receipt.Request == nil {
			batch.Reason = receipt.Reason
			break
		}
		handoffs = append(handoffs, r.holdDispatchLease(*receipt.Request))
		batch.Runs = append(batch.Runs, DispatchedRun{Request: *receipt.Request})
	}
	return batch, nil
}

func (b *DispatchBatch) start(ctx context.Context, i int, execute func(context.Context, ExecutionRequest) (SettleReceipt, error)) {
	ctx, cancel := context.WithCancel(ctx)
	result := make(chan DispatchResult, 1)
	b.Runs[i].Cancel, b.Runs[i].Done = cancel, result
	q := b.Runs[i].Request
	b.active.Add(1)
	go func() {
		defer b.active.Done()
		defer cancel()
		defer close(result)
		receipt, err := execute(ctx, q)
		result <- DispatchResult{Receipt: receipt, Err: err}
	}()
}
