package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// NativeInvocationDispatch is a trusted composition port: it reserves and
// dispatches the exact request through the bounded executor, returning its durable
// dispatch identity. It must not implement retry or execute local Tools.
type NativeInvocationDispatch func(context.Context, InvocationRequest) (string, error)

// ExecuteNative keeps the existing per-Run restart fence and progress policy.
// Route/context/grant preparation belongs to composition, not this portable loop.
func (e *AgentExecutor) ExecuteNative(ctx context.Context, c LoopCommand, input InvocationRequest, dispatch NativeInvocationDispatch) (r LoopResult, err error) {
	if c.CodexComposition {
		return r, ErrConflict
	}
	if dispatch == nil || c.Progress.Revision == "" || c.Progress.WindowSteps == 0 || c.Progress.WindowSteps > 1<<32 {
		return r, ErrUnavailable
	}
	if err = validateInvocationRequest(input); err != nil {
		return r, err
	}
	if err = e.store.authorizeNativeRequest(ctx, c.Lane, c.Run, input); err != nil {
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
	return e.executeNativeLoop(ctx, c, m, input, dispatch, r, e.finishNativeLoop, nil)
}

// The caller owns the durable loop/budget fence and exact request binding.
func (e *AgentExecutor) executeNativeLoop(ctx context.Context, c LoopCommand, m RunManifest, input InvocationRequest, dispatch NativeInvocationDispatch, initial LoopResult, finish func(context.Context, LoopCommand, *LoopResult) error, prepare func(context.Context, *InvocationRequest) error) (r LoopResult, err error) {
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
	if err := e.store.recordCodexElapsed(caller, c.Run, budget.elapsed()); err != nil {
		return r, err
	}
	p := newProgressTracker(c.Progress, r.ContextView)
	if r.Progress.Step != 0 {
		p.checkpoint = r.Progress
	}
	defer func() {
		if r.Outcome != "waiting" {
			if saveErr := e.store.recordCodexElapsed(caller, c.Run, budget.elapsed()); saveErr != nil {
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
		} else if r.Outcome == "budget_exhausted" {
			// A successfully persisted controlled budget stop supersedes the
			// execution deadline error that led into its no-send cleanup.
			err = nil
		}
	}()
	ctx = withWorkspaceObservation(ctx)
	err = e.runNativeTurns(ctx, c, input, dispatch, p, &r, prepare)
	return r, err
}

func (e *AgentExecutor) runNativeTurns(ctx context.Context, c LoopCommand, input InvocationRequest, dispatch NativeInvocationDispatch, p *progressTracker, r *LoopResult, prepare func(context.Context, *InvocationRequest) error) (err error) {
	for {
		if err = ctx.Err(); err != nil {
			r.Outcome = "cancelled"
			return err
		}
		if stopped, stopErr := e.admitWorkerTurn(ctx, c, &input, r); stopped || stopErr != nil {
			return stopErr
		}
		if err = e.store.recordLoopBoundary(ctx, c, r, "dispatch"); err != nil {
			return err
		}
		r.InvocationOrdinal++
		input.ID = fmt.Sprintf("%s-inv-%d", c.Run, r.InvocationOrdinal)
		id, callErr := e.dispatchNativeInbox(ctx, c, &input, dispatch, prepare)
		if id != "" {
			r.Dispatches = append(r.Dispatches, id)
		}
		if errors.Is(callErr, errRecoveredNoDispatch) || errors.Is(callErr, errRecoveredSettledFailure) {
			continue
		}
		if callErr != nil {
			return e.nativeCallFailure(ctx, c, input, id, callErr, r)
		}
		turn, turnErr := e.store.consumeNativeResponse(ctx, c, input, id)
		if turnErr != nil {
			return turnErr
		}
		if err = e.observeNativeTurn(ctx, c, input.ID, turn, p, r); err != nil {
			return err
		}
		if finished, err := e.advanceNativeInput(ctx, c, &input, turn, r); finished || err != nil {
			return err
		}
	}
}

func (e *AgentExecutor) advanceNativeInput(ctx context.Context, c LoopCommand, input *InvocationRequest, turn NativeTurn, r *LoopResult) (bool, error) {
	input.Content = append(input.Content, turn.Content...)
	input.Private = append(input.Private, turn.Private...)
	if turn.Output != nil {
		r.Output, r.Outcome = turn.Output, "completed"
		return e.checkSubmittedTokens(ctx, c, input, r)
	}
	if r.Progress.Guidance != "" {
		input.Content = append(input.Content, InvocationContent{ID: input.ID + "-progress-guidance", Kind: "text", Role: "user", Text: r.Progress.Guidance})
	}
	return false, nil
}

func (e *AgentExecutor) observeNativeTurn(ctx context.Context, c LoopCommand, invocation string, turn NativeTurn, p *progressTracker, r *LoopResult) error {
	if c.CodexComposition {
		view, err := e.store.ContextHead(ctx, c.Lane, c.Run)
		if err != nil {
			return err
		}
		r.ContextView, p.checkpoint.ContextView = view.ID, view.ID
	}
	p.checkpoint.Signal = "no_new_material"
	for _, item := range turn.Content {
		if item.Call == nil {
			continue
		}
		tool, err := decodeNativeTool(*item.Call)
		if err != nil {
			return err
		}
		result, err := e.store.nativeToolReceipt(ctx, c.Run, tool)
		if err != nil {
			return err
		}
		r.Calls = append(r.Calls, tool.ID)
		p.observe(&LoopTool{Name: tool.Tool}, result)
	}
	if err := e.recordNativeProgress(ctx, c, invocation, p, r); err != nil {
		return err
	}
	return e.store.recordLoopBoundary(ctx, c, r, "consume")
}

// Re-read accounting written by dispatch settlement; never overwrite it with a
// pre-dispatch in-memory budget snapshot. Interrupted executions remain fenced.
func (e *AgentExecutor) finishNativeLoop(ctx context.Context, c LoopCommand, r *LoopResult) error {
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
	if err := e.projectNativeStop(ctx, persist, c, r, &budget); err != nil {
		return err
	}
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

func (e *AgentExecutor) nativeCallFailure(ctx context.Context, c LoopCommand, input InvocationRequest, id string, cause error, r *LoopResult) error {
	if c.CodexComposition {
		return e.store.suspendLoop(ctx, c, input, r, cause)
	}
	return e.parkNativeContext(ctx, c, input, cause, r)
}

func (e *AgentExecutor) projectNativeStop(ctx, persist context.Context, c LoopCommand, r *LoopResult, budget *BudgetSummary) error {
	// Caller cancellation is not permission to seal an execution. A local wall
	// stop is controlled only after all durable dispatch/effect fences drain.
	if ctx.Err() != nil {
		r.Outcome = "interrupted"
	} else if r.Outcome != "completed" && reached(budget.Limits.WallMilliseconds, budget.WallMilliseconds) {
		if _, err := e.store.nativeBudgetStop(persist, c, r); err != nil {
			return err
		}
	}
	if r.Outcome == "budget_exhausted" {
		if err := e.alignNativeParkCheckpoint(persist, c, r); err != nil {
			return err
		}
		budget.Reason = r.Budget.Reason
		budget.TokenAssessment = r.Budget.TokenAssessment
		budget.RemainingWork = r.Budget.RemainingWork
		budget.Resumable = nativeBudgetSettled(*budget)
	}
	if r.Outcome == string(ContextCapacityExceeded) {
		budget.Reason = r.Outcome
		budget.Resumable = nativeBudgetSettled(*budget)
	}
	return nil
}
