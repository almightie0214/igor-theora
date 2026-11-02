package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// A pending source means the failure choice must finish before any stage work.
func (e *Engine) attemptReturnEntry(ctx context.Context, task graph.Task) (*attemptState, error) {
	if task.Attempt == 0 {
		return nil, nil
	}
	source, err := e.deps.Store.PendingAttemptChoice(ctx, ref(task))
	if err != nil || source == 0 {
		return nil, err
	}
	a := e.newAttempt(task, nil)
	a.entry, a.choiceSource = "attempt_choice", source
	return a, a.compareErr
}

// returnAttempt applies the only rule after an exhausted failure: retry, or split after a failed retry.
func (e *Engine) returnAttempt(ctx context.Context, a *attemptState) outcome {
	if err := e.answerExecution(ctx, a); err != nil {
		return e.choiceOutcome(ctx, err)
	}
	run, eligible, err := e.attemptAdviceSource(ctx, a.task, a.choiceSource)
	if err != nil {
		return e.choiceOutcome(ctx, err)
	}
	if !eligible {
		return e.choiceOutcome(ctx, fmt.Errorf("failure source is no longer an exhausted failure"))
	}
	state, err := e.deps.Store.TaskExecution(ctx, ref(a.task))
	if err != nil {
		return e.choiceOutcome(ctx, err)
	}
	if _, err := e.deps.Store.RecordAttemptAdvice(ctx, ref(a.task), a.choiceSource, e.deps.Clock.Now()); err != nil {
		return e.choiceOutcome(ctx, err)
	}
	if _, err := e.deps.Store.StartAttemptAdvice(ctx, ref(a.task), a.choiceSource, state.Generation, e.deps.Clock.Now()); err != nil {
		return e.choiceOutcome(ctx, err)
	}
	if err := e.loadModelTurn(ctx, a); err != nil {
		return e.choiceOutcome(ctx, err)
	}
	if graph.ChooseFailure(run.Failure, a.modelTurn != nil, a.compare != nil) != graph.ChoiceSplit {
		return e.retryAttempt(ctx, a, false)
	}
	seq, err := e.splitDecision(ctx, a)
	if err != nil {
		if choiceInterrupted(ctx, err) {
			return e.choiceOutcome(ctx, err)
		}
		// The split-writing child is never rerun; its failure retries the already available next attempt.
		e.deps.Logger.Warn("failure split fallback", "task", a.task.GoalID+"/"+a.task.ID, "reason", err.Error())
		return e.retryAttempt(ctx, a, true)
	}
	return e.choiceOutcome(ctx, e.applyAttemptSplit(ctx, ref(a.task), a.choiceSource, seq))
}

// splitDecision runs one split-writing child and returns the decision it recorded.
func (e *Engine) splitDecision(ctx context.Context, a *attemptState) (int64, error) {
	child, err := e.attemptAdvice(ctx, a, a.choiceSource)
	if err != nil {
		return 0, err
	}
	decisions, err := e.deps.Store.Decisions(ctx, ref(a.task))
	if err != nil {
		return 0, err
	}
	for _, decision := range decisions {
		if decision.RunID == child.ID {
			return decision.Seq, nil
		}
	}
	return 0, fmt.Errorf("split child recorded no decision")
}

func (e *Engine) retryAttempt(ctx context.Context, a *attemptState, fallback bool) outcome {
	state, err := e.deps.Store.TaskExecution(ctx, ref(a.task))
	if err != nil {
		return e.choiceOutcome(ctx, err)
	}
	plan, err := e.nextModelTurn(ctx, a, a.choiceSource, state.Generation)
	if err != nil {
		return e.choiceOutcome(ctx, err)
	}
	if err := e.deps.Store.ApplyAttemptContinue(ctx, ref(a.task), a.choiceSource, plan, e.deps.Clock.Now(), fallback); err != nil {
		return e.choiceOutcome(ctx, err)
	}
	return outcome{}
}

// Applying a choice is already atomic in Store; collection must not apply a second transition.
func (e *Engine) choiceOutcome(ctx context.Context, err error) outcome {
	if err != nil && choiceInterrupted(ctx, err) {
		return outcome{event: graph.Event{Kind: graph.AttemptFailed, Failure: graph.Interrupted}}
	}
	return outcome{err: err}
}

func choiceInterrupted(ctx context.Context, err error) bool {
	if err == store.ErrTaskInputStopped {
		return true
	}
	if !errors.Is(err, store.ErrTaskInputStopped) {
		return ctx.Err() != nil && runFailure(ctx, err) == nil
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, cause := range joined.Unwrap() {
			if !choiceInterrupted(ctx, cause) {
				return false
			}
		}
		return len(joined.Unwrap()) > 0
	}
	if cause := errors.Unwrap(err); cause != nil {
		return choiceInterrupted(ctx, cause)
	}
	return false
}
