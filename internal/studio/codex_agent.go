package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
)

// ExecuteCodex owns preparation under the same durable Run and lifetime-budget
// fence as execution. A crash never grants permission to repeat preparation.
func (e *AgentExecutor) ExecuteCodex(ctx context.Context, c LoopCommand, http *CodexExecutor) (r LoopResult, err error) {
	for resume := false; ; resume = true {
		changed := e.store.AvailabilityChanges()
		r, err = e.executeCodexTurn(ctx, c, http, resume)
		if !errors.Is(err, ErrRunWaiting) || c.OnWaiting == nil || errors.Is(err, nativeprocess.ErrCleanupIncomplete) {
			return r, err
		}
		if c.OnWaiting != nil {
			if err = c.OnWaiting(ctx, r); err != nil {
				return r, errors.Join(ErrRunWaiting, err)
			}
		}
		if err = e.store.WaitForCapacity(ctx, c.Run, changed); err != nil {
			return r, errors.Join(ErrRunWaiting, err)
		}
	}
}

func (e *AgentExecutor) executeCodexTurn(ctx context.Context, c LoopCommand, http *CodexExecutor, resume bool) (r LoopResult, err error) {
	m, route, _, err := e.store.selectionMaterial(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run})
	if err != nil {
		return r, err
	}
	if http == nil || http.store != e.store || route.Protocol != CodexProtocol || c.MaxOutputTokens != 0 || c.NativeRequestDigest != "" || c.CodexComposition {
		return r, ErrUnavailable
	}
	if m.Admission.Origin.Kind != OriginWorkExecution || !validAgentProgress(c.Progress) {
		return r, ErrConflict
	}
	if err := e.bindExecutionClaim(ctx, &c, m); err != nil {
		return r, err
	}
	c.CodexComposition = true
	c.cursor = new(int64)
	ctx = e.loopContext(ctx, c)
	c.conductor = func(ctx context.Context, request budgetplan.Request) (budgetplan.Assessment, error) {
		return e.executeTokenConductor(ctx, c, http, request)
	}
	defer func() { r.owner = nil; r.cursor = nil }()
	defer func() {
		if err != nil && r.owner != nil && !errors.Is(err, ErrRunWaiting) && !runtimeInvestigationOutcome(r.Outcome) {
			err = errors.Join(err, e.store.suspendLoop(ctx, c, InvocationRequest{}, &r, err))
		}
	}()
	return e.resumeOrBeginCodexLoop(ctx, c, http, m, resume)
}

func (e *AgentExecutor) resumeOrBeginCodexLoop(ctx context.Context, c LoopCommand, http *CodexExecutor, m RunManifest, resume bool) (LoopResult, error) {
	if resume {
		if saved, found, err := e.resumeLoop(ctx, c, http, m); found || err != nil {
			return saved, err
		}
		return LoopResult{}, ErrConflict
	}
	r, fresh, err := e.store.beginLoop(ctx, c)
	if err != nil || !fresh {
		return r, err
	}
	r.Run, r.ManifestDigest, r.owner, r.cursor = c.Run, m.Digest, c.Claim, c.cursor
	if err = e.store.refreshOwnerBriefing(ctx, &c, m); err != nil {
		return r, err
	}
	return e.executeCodexPrepared(ctx, c, m, http, r)
}

func (e *AgentExecutor) executeCodexPrepared(ctx context.Context, c LoopCommand, m RunManifest, http *CodexExecutor, r LoopResult) (LoopResult, error) {
	r.Run, r.ManifestDigest, r.Outcome = c.Run, m.Digest, "interrupted"
	r.owner = c.Claim
	r.cursor = c.cursor
	if m.Admission.Budget.Allocation != nil {
		if stopped, err := e.admitWorkerTurn(ctx, c, &InvocationRequest{}, &r); stopped || err != nil {
			if stopped && r.cursor != nil {
				err = e.finishAgentLoop(ctx, c, &r)
			}
			return r, err
		}
	}
	caller := ctx
	budget := newLoopBudget(*r.Budget)
	view, selected, rejected, err := e.prepareCodexExecution(ctx, c, m, http, fixContextBudget(m, *r.Budget), r.InvocationOrdinal+1)
	if err != nil || view.State != "ready" {
		return e.finishCodexPreparationResult(caller, c, http, r, view, rejected, err, budget.elapsed())
	}
	bound, err := e.store.bindCodexLoop(ctx, c, view)
	if err != nil {
		return e.closeCodexPreparation(caller, c, http, r, budget.elapsed(), err)
	}
	r.ContextView = view.ID
	finish := func(ctx context.Context, c LoopCommand, r *LoopResult) error {
		if r.Outcome != "waiting" {
			if err := e.store.recordRunElapsed(ctx, c.Run, budget.elapsed()); err != nil {
				return err
			}
		}
		if len(r.Dispatches) == 0 && (r.Outcome == "interrupted" || r.Outcome == "cancelled" || r.Outcome == "budget_exhausted") {
			closed, err := e.closeCodexPreparation(caller, c, http, *r, budget.elapsed(), nil)
			*r = closed
			return err
		}
		return e.finishAgentLoop(caller, c, r)
	}
	composer := &codexCallComposer{agent: e, http: http, command: c, view: view, selected: selected, briefingApplied: len(c.Briefing) > 0, mappings: slices.Clone(view.Mappings)}
	return e.executeAgentLoop(ctx, bound, m, *view.Invocation, composer.dispatch, r, finish, composer.prepare)
}

func (e *AgentExecutor) finishCodexPreparationResult(ctx context.Context, c LoopCommand, http *CodexExecutor, r LoopResult, view ContextView, rejected bool, cause error, elapsed uint64) (LoopResult, error) {
	if errors.Is(cause, ErrAccountUnavailable) {
		r.InvocationOrdinal++
		if err := e.store.recordRunElapsed(ctx, c.Run, elapsed); err != nil {
			return r, err
		}
		return r, e.store.suspendLoop(ctx, c, InvocationRequest{}, &r, cause)
	}
	if !rejected {
		return e.closeCodexPreparation(ctx, c, http, r, elapsed, cause)
	}
	if cause != nil {
		return r, cause
	}
	if view.Rejected == nil {
		r.ContextView = view.ID
		return r, &toolWaitError{Reasons: []string{view.Reason}, cause: ErrUnavailable}
	}
	completed, err := e.CompleteContextPark(ctx, c.Lane, c.Run, view.ID)
	if err == nil {
		return completed, nil
	}
	r.Outcome, r.Output, r.OutputDigest = "interrupted", nil, [32]byte{}
	return r, executionPersistenceWait(err)
}

func (e *AgentExecutor) prepareCodexExecution(ctx context.Context, c LoopCommand, m RunManifest, http *CodexExecutor, budget BudgetSummary, ordinal uint64) (ContextView, SelectionReceipt, bool, error) {
	view, selected, err := e.prepareCodexLoop(ctx, c, m, budget, ordinal)
	if err != nil || view.State == "ready" || view.Reason != string(ContextCapacityExceeded) {
		return view, selected, false, err
	}
	view, err = e.pageCodexPreparation(ctx, c, http)
	return view, SelectionReceipt{}, true, err
}

func (e *AgentExecutor) pageCodexPreparation(ctx context.Context, c LoopCommand, http *CodexExecutor) (ContextView, error) {
	view, err := e.store.refuseCodexPreparation(ctx, c, []string{string(ContextCapacityExceeded)})
	if err != nil {
		return view, err
	}
	if view.Rejected == nil || view.Rejected.Operation.OperationID == "" {
		return view, nil
	}
	if err = http.SettleContextPark(ctx, c.Lane, c.Run, view.ID); err != nil {
		return view, err
	}
	paged, pageErr := e.pageLatestContext(ctx, c)
	if errors.Is(pageErr, ErrUnavailable) {
		return view, nil
	}
	return paged, pageErr
}

func (e *AgentExecutor) pageLatestContext(ctx context.Context, command LoopCommand) (ContextView, error) {
	for {
		if err := e.validateLoopExecution(ctx, command); err != nil {
			return ContextView{}, err
		}
		view, err := e.store.PageContext(ctx, command.Lane, command.Run)
		if !errors.Is(err, errContextPagingStale) {
			return view, err
		}
	}
}

func validAgentProgress(p ProgressPolicy) bool {
	return p.Revision != "" && p.WindowSteps > 0 && p.WindowSteps <= 1<<32
}

func (e *AgentExecutor) prepareCodexLoop(ctx context.Context, c LoopCommand, m RunManifest, budget BudgetSummary, ordinal uint64) (ContextView, SelectionReceipt, error) {
	first := fmt.Sprintf("%s-inv-%d", c.Run, ordinal)
	selection := SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: first, Dispatch: first + "-http", Claim: c.Claim}
	selected, _, err := e.store.selectAvailableCall(ctx, selection)
	if err != nil {
		return ContextView{}, selected, e.store.recordSelectionFailure(ctx, selection, err)
	}
	history, mappings, err := e.store.workContinuationHistory(ctx, m)
	if err != nil {
		return ContextView{}, selected, err
	}
	if len(history.Content) == 0 {
		history.Content = []InvocationContent{{ID: "task", Kind: "text", Role: "user", Text: "Execute the protected WorkExecution task and submit the required role result."}}
	}
	if len(c.Briefing) == 0 {
		c.Briefing, err = e.store.SessionWorkBriefing(ctx, m)
		if err != nil {
			return ContextView{}, selected, err
		}
	}
	request, err := e.store.ComposeCodexRequest(ctx, c.Lane, c.Run, selected, history)
	if err != nil {
		return ContextView{}, selected, err
	}
	checkpoint := "Agent Run admitted"
	if budget.CheckpointRun != "" {
		raw, err := json.Marshal(struct {
			Run      AgentRunID
			Progress ProgressCheckpoint
		}{budget.CheckpointRun, budget.Checkpoint})
		if err != nil {
			return ContextView{}, selected, err
		}
		checkpoint = string(raw)
	}
	view, err := e.store.ComposeInvocationContext(ctx, InvocationContextCommand{Lane: c.Lane, Run: c.Run, Request: request, Checkpoint: checkpoint, RemainingWork: budget.RemainingWork, Briefing: c.Briefing, Mappings: mappings})
	return view, selected, err
}

// An error is never itself evidence. Store verifies that preparation still owns
// the fence and no HTTP intent exists before issuing an immutable refusal.
func (e *AgentExecutor) closeCodexPreparation(ctx context.Context, c LoopCommand, http *CodexExecutor, r LoopResult, elapsed uint64, cause error) (LoopResult, error) {
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := e.store.recordRunElapsed(persist, c.Run, elapsed); err != nil {
		return r, err
	}
	reasons := selectionFailureReasons(cause)
	if len(reasons) == 0 {
		reasons = []string{runtimeInvestigationCode(cause)}
	}
	view, err := e.store.refuseCodexPreparation(persist, c, reasons)
	if err != nil {
		return r, err
	}
	if view.Rejected.Operation.OperationID != "" {
		if err = http.SettleContextPark(persist, c.Lane, c.Run, view.ID); err != nil {
			return r, err
		}
	}
	// Receipt drain is detached; terminal classification still observes the
	// original caller, including cancellation during preparation or settlement.
	completed, err := e.CompleteContextPark(ctx, c.Lane, c.Run, view.ID)
	if err != nil {
		r.Outcome, r.Output, r.OutputDigest = "interrupted", nil, [32]byte{}
		return r, err
	}
	return completed, nil
}
