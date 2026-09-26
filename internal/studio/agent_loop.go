package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// InvocationDispatch is a trusted composition port: it reserves and
// dispatches the exact request through the bounded executor, returning its durable
// dispatch identity. It must not implement retry or execute local Tools.
type InvocationDispatch func(context.Context, InvocationRequest) (string, error)

// ExecutePreparedRun keeps the existing per-Run restart fence and progress policy.
// Route/context/grant preparation belongs to composition, not this portable loop.
func (e *AgentExecutor) ExecutePreparedRun(ctx context.Context, c LoopCommand, input InvocationRequest, dispatch InvocationDispatch) (r LoopResult, err error) {
	if c.CodexComposition {
		return r, ErrConflict
	}
	if dispatch == nil || c.Progress.Revision == "" || c.Progress.WindowSteps == 0 || c.Progress.WindowSteps > 1<<32 {
		return r, ErrUnavailable
	}
	if err = validateInvocationRequest(input); err != nil {
		return r, err
	}
	if err = e.store.authorizeInvocationRequest(ctx, c.Lane, c.Run, input); err != nil {
		return r, err
	}
	m, err := e.store.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return r, err
	}
	if m.Admission.Origin.Kind != OriginNodeRun {
		return r, ErrConflict
	}
	_, requestDigest, digestErr := CanonicalInvocationRequest(input)
	if digestErr != nil {
		return r, digestErr
	}
	c.NativeRequestDigest = fmt.Sprintf("%x", requestDigest)
	var fresh bool
	r, fresh, err = e.store.beginLoop(ctx, c)
	if err != nil || !fresh {
		return r, err
	}
	return e.executeAgentLoop(ctx, c, m, input, dispatch, r, e.finishAgentLoop, nil)
}

// The caller owns the durable loop/budget fence and exact request binding.
func (e *AgentExecutor) executeAgentLoop(ctx context.Context, c LoopCommand, m RunManifest, input InvocationRequest, dispatch InvocationDispatch, initial LoopResult, finish func(context.Context, LoopCommand, *LoopResult) error, prepare func(context.Context, *InvocationRequest) error) (r LoopResult, err error) {
	r = initial
	ctx = e.loopContext(ctx, c)
	caller := ctx
	budget := newLoopBudget(*r.Budget)
	r.Run, r.ManifestDigest, r.Outcome = c.Run, m.Digest, "interrupted"
	r.owner = c.Claim
	r.cursor = c.cursor
	if r.ContextView == "" {
		r.ContextView = m.Admission.ContextView
	}
	if err := e.store.recordRunElapsed(caller, c.Run, budget.elapsed()); err != nil {
		return r, err
	}
	p := newProgressTracker(c.Progress, r.ContextView)
	if r.Progress.Step != 0 {
		p.checkpoint = r.Progress
	}
	defer func() {
		if c.CodexComposition && r.cursor == nil {
			return // The owner already sealed this stop and released its loop fence.
		}
		if r.Outcome != "waiting" {
			if saveErr := e.store.recordRunElapsed(caller, c.Run, budget.elapsed()); saveErr != nil {
				r.Outcome, r.Output, r.OutputDigest = "interrupted", nil, [32]byte{}
				err = saveErr
				return
			}
		}
		if saveErr := finish(caller, c, &r); saveErr != nil {
			// No durable terminal means no complete receipt, even if all model
			// turns finished. Bridge must retain the original execution fence.
			r.Outcome, r.Output, r.OutputDigest = "interrupted", nil, [32]byte{}
			err = saveErr
		}
	}()
	ctx = withWorkspaceObservation(ctx)
	err = e.runAgentTurns(ctx, c, input, dispatch, p, &r, prepare)
	return r, err
}

func (e *AgentExecutor) runAgentTurns(ctx context.Context, c LoopCommand, input InvocationRequest, dispatch InvocationDispatch, p *progressTracker, r *LoopResult, prepare func(context.Context, *InvocationRequest) error) (err error) {
	for {
		if err = ctx.Err(); err != nil {
			r.Outcome = "cancelled"
			return err
		}
		if stopped, stopErr := e.admitWorkerTurn(ctx, c, &input, r); stopped || stopErr != nil {
			return stopErr
		}
		if err = e.store.recordLoopBoundary(ctx, c, r, "dispatch"); err != nil {
			return executionPersistenceWait(err)
		}
		r.InvocationOrdinal++
		input.ID = fmt.Sprintf("%s-inv-%d", c.Run, r.InvocationOrdinal)
		id, callErr := e.dispatchInvocationInbox(ctx, c, &input, dispatch, prepare)
		if id != "" {
			r.Dispatches = append(r.Dispatches, id)
		}
		if errors.Is(callErr, errRecoveredNoDispatch) || errors.Is(callErr, errRecoveredSettledFailure) {
			continue
		}
		if callErr != nil {
			return e.handleLoopFailure(ctx, c, input, callErr, r)
		}
		turn, turnErr := e.store.consumeInvocationResponse(ctx, c, input, id)
		if turnErr != nil {
			return turnErr
		}
		if err = e.observeInvocationTurn(ctx, c, input.ID, turn, p, r); err != nil {
			var repeated *repeatedToolFailureError
			if errors.As(err, &repeated) {
				return e.handleLoopFailure(ctx, c, input, err, r)
			}
			return err
		}
		if finished, err := e.advanceInvocationInput(ctx, c, &input, turn, r); finished || err != nil {
			return err
		}
	}
}

func (e *AgentExecutor) advanceInvocationInput(ctx context.Context, c LoopCommand, input *InvocationRequest, turn InvocationTurn, r *LoopResult) (bool, error) {
	stripInvocationRetrieval(input)
	stripContextTrail(input)
	stripContextArchiveProjection(input)
	input.Content = append(input.Content, turn.Content...)
	input.Private = append(input.Private, turn.Private...)
	if turn.Output != nil {
		r.Output, r.Outcome, r.ContextBinding = turn.Output, "completed", turn.Binding
		return e.checkSubmittedTokens(ctx, c, input, r)
	}
	if r.Progress.Guidance != "" {
		input.Content = append(input.Content, InvocationContent{ID: input.ID + "-progress-guidance", Kind: "text", Role: "user", Text: r.Progress.Guidance})
	}
	return false, nil
}

func (e *AgentExecutor) observeInvocationTurn(ctx context.Context, c LoopCommand, invocation string, turn InvocationTurn, p *progressTracker, r *LoopResult) error {
	if c.CodexComposition {
		view, err := e.store.ContextHead(ctx, c.Lane, c.Run)
		if err != nil {
			return err
		}
		r.ContextView, p.checkpoint.ContextView = view.ID, view.ID
	}
	p.checkpoint.Signal = "no_new_material"
	for _, tool := range turn.calls {
		result, err := e.store.observedToolReceipt(ctx, c.Run, tool)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		r.Calls = append(r.Calls, tool.ID)
		p.observe(tool, result)
	}
	if err := e.recordInvocationProgress(ctx, c, invocation, p, r); err != nil {
		return progressObservationError(err)
	}
	return executionPersistenceWait(e.store.recordLoopBoundary(ctx, c, r, "consume"))
}

func progressObservationError(err error) error {
	var repeated *repeatedToolFailureError
	if errors.As(err, &repeated) {
		return err
	}
	return executionPersistenceWait(err)
}

func executionPersistenceWait(err error) error {
	if err == nil {
		return nil
	}
	return &toolWaitError{Reasons: []string{"execution_persistence_uncommitted"}, cause: err}
}

// Re-read accounting written by dispatch settlement; never overwrite it with a
// pre-dispatch in-memory budget snapshot. Interrupted executions remain fenced.
func (e *AgentExecutor) finishAgentLoop(ctx context.Context, c LoopCommand, r *LoopResult) error {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var raw []byte
	if err := e.store.db.QueryRowContext(persist, `SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		return err
	}
	var budget BudgetSummary
	if err := json.Unmarshal(raw, &budget); err != nil {
		return err
	}
	projectAgentStop(ctx, r, &budget)
	// A pre-dispatch stop has no work checkpoint of its own. Preserve both
	// inherited material and its origin until this Run observes a completed step.
	if r.Progress.Step != 0 {
		budget.Checkpoint, budget.CheckpointRun = r.Progress, c.Run
	}
	r.Budget = &budget
	switch r.Outcome {
	case "waiting":
		return nil
	case "interrupted", "cancelled":
		return nil
	}
	if len(budget.Unsettled) != 0 || len(budget.SettlementUnsettled) != 0 || len(budget.UnsettledEffects) != 0 {
		r.Output = nil
		r.Outcome = "interrupted"
		return ErrConflict
	}
	return e.store.saveLoop(persist, r)
}

func (e *AgentExecutor) handleLoopFailure(ctx context.Context, c LoopCommand, input InvocationRequest, cause error, r *LoopResult) error {
	if _, ok := errors.AsType[*codexContextPark](cause); ok {
		return e.parkInvocationContext(ctx, c, input, cause, r)
	}
	if c.CodexComposition {
		return e.store.suspendLoop(ctx, c, input, r, cause)
	}
	return e.parkInvocationContext(ctx, c, input, cause, r)
}

func projectAgentStop(ctx context.Context, r *LoopResult, budget *BudgetSummary) {
	// Caller cancellation is not permission to seal an execution.
	if ctx.Err() != nil {
		r.Outcome = "interrupted"
	}

	if r.Outcome == "budget_exhausted" {
		budget.Reason = r.Budget.Reason
		budget.TokenAssessment = r.Budget.TokenAssessment
		budget.RemainingWork = r.Budget.RemainingWork
		budget.Resumable = runBudgetSettled(*budget)
	}
	if r.Outcome == string(ContextCapacityExceeded) {
		budget.Reason = r.Outcome
		budget.Resumable = runBudgetSettled(*budget)
	}
}
