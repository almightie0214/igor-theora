package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"sync"
)

// DispatchCommand drains the currently ready, nonconflicting frontier.
// A new pass needs a new Claim.CommandID after a resource wait.
// The executor must renew its claim and settle trusted effect/result evidence.
// Flow never infers effect termination from a returned error or cancellation.
type DispatchCommand struct {
	Claim ClaimCommand
}

type DispatchResult struct {
	Receipt SettleReceipt
	Err     error
}

// ExecutionDispatch is one exact live executor authority. It is transient
// delivery identity, not a public control target or a new source of authority.
type ExecutionDispatch struct {
	Project    ProjectKey
	Goal       GoalID
	Task       TaskID
	RunID      string
	Epoch      int64
	ClaimToken string
}

type ExecutionStopEvent struct {
	Target     ExecutionTarget
	Generation uint64
	Dispatches []ExecutionDispatch
}

func DispatchIdentity(q ExecutionRequest) ExecutionDispatch {
	return ExecutionDispatch{Project: q.Project, Goal: q.Goal, Task: q.Task, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
}

// ObserveExecutionStops connects Flow's committed stop receipt to Bridge's
// transient cancellation registry. The observer must not call back into Flow.
func (r Root) ObserveExecutionStops(observer func(ExecutionStopEvent)) func() {
	if r.store == nil || observer == nil {
		return func() {}
	}
	r.store.stopMu.Lock()
	r.store.stopID++
	id := r.store.stopID
	if r.store.stopEvent == nil {
		r.store.stopEvent = make(map[uint64]func(ExecutionStopEvent))
	}
	r.store.stopEvent[id] = observer
	r.store.stopMu.Unlock()
	return func() {
		r.store.stopMu.Lock()
		delete(r.store.stopEvent, id)
		r.store.stopMu.Unlock()
	}
}

func (r Root) notifyExecutionStop(event ExecutionStopEvent) {
	r.store.stopMu.Lock()
	observers := make([]func(ExecutionStopEvent), 0, len(r.store.stopEvent))
	for _, observer := range r.store.stopEvent {
		observers = append(observers, observer)
	}
	r.store.stopMu.Unlock()
	for _, observer := range observers {
		observer(event)
	}
}

// ExecutionDispatchHeld authenticates the exact live dispatch before checking
// its durable self/ancestor hold. A replaced epoch or token is stale, not held.
func (r Root) ExecutionDispatchHeld(ctx context.Context, dispatch ExecutionDispatch) (held bool, err error) {
	if r.store == nil {
		return false, ErrRuntimeUnavailable
	}
	s := r.store
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed {
		return false, ErrRuntimeUnavailable
	}
	conn, err := s.connection(ctx)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var goal GoalID
	var task TaskID
	var stopped bool
	err = tx.QueryRowContext(ctx, `SELECT g.goal_id,g.task_id,EXISTS(SELECT 1 FROM flow_execution_stopped_dispatches d
  WHERE d.project=r.project AND d.run_id=r.id AND d.epoch=r.epoch AND d.claim_token=r.claim_token) FROM flow_runs r
 JOIN flow_graphs g ON g.project=r.project AND g.id=r.graph_id AND g.revision=r.graph_revision
 JOIN flow_claims s ON s.project=r.project AND s.run_id=r.id AND s.epoch=r.epoch AND s.claim_token=r.claim_token AND s.state='active'
 WHERE r.project=? AND r.id=? AND r.state='running' AND r.epoch=? AND r.claim_token=?`, dispatch.Project, dispatch.RunID, dispatch.Epoch, dispatch.ClaimToken).Scan(&goal, &task, &stopped)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrStaleRun
	}
	if err != nil {
		return false, err
	}
	if goal != dispatch.Goal || task != dispatch.Task {
		return false, ErrStaleRun
	}
	if stopped {
		return true, nil
	}
	return effectiveExecutionHold(ctx, tx, dispatch.Project, goal, task)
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

// DispatchReady serially claims in Flow's deterministic order until no currently
// admissible work remains, then starts the set concurrently outside transactions.
// Replayed receipts never authorize dispatch.
// Executor errors stay in that Run's result and do not cancel its siblings.
func (r Root) DispatchReady(ctx context.Context, c DispatchCommand, execute func(context.Context, ExecutionRequest) (SettleReceipt, error)) (*DispatchBatch, error) {
	return r.dispatchReady(ctx, c, execute, r.Claim)
}

func (r Root) dispatchReady(ctx context.Context, c DispatchCommand, execute func(context.Context, ExecutionRequest) (SettleReceipt, error), claimNext func(context.Context, ClaimCommand) (ClaimReceipt, error)) (*DispatchBatch, error) {
	batch := &DispatchBatch{}
	if execute == nil {
		return batch, invalid(InvalidPolicy, "dispatch", "executor required")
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
	for i := 0; ; i++ {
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
	b.active.Go(func() {
		defer cancel()
		defer close(result)
		receipt, err := execute(ctx, q)
		result <- DispatchResult{Receipt: receipt, Err: err}
	})
}
