package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Read durable choices before any stage reconstruction, even with production off.
func (e *Engine) attemptReturnEntry(ctx context.Context, task graph.Task) (a *attemptState, err error) {
	defer func() {
		if err != nil {
			err = &attemptChoiceReadError{err}
		}
	}()
	if task.Attempt == 0 {
		return nil, nil
	}
	source, err := e.deps.Store.PendingAttemptChoice(ctx, ref(task))
	if err != nil {
		return nil, err
	}
	if source == 0 {
		active, err := e.deps.Store.AttemptChoicesActive(ctx)
		if err != nil || !active {
			return nil, err
		}
		source, err = e.attemptFailureSource(ctx, task)
		if err != nil {
			return nil, err
		}
	}
	if source == 0 {
		return nil, nil
	}
	a = e.newAttempt(task, nil)
	a.entry, a.choiceSource, a.choiceAdmission = "attempt_choice", source, true
	state, err := e.deps.Store.TaskExecution(ctx, ref(task))
	if err != nil {
		return nil, err
	}
	a.choiceGeneration = state.Generation
	return a, a.compareErr
}

func (e *Engine) attemptFailureSource(ctx context.Context, task graph.Task) (int64, error) {
	runs, err := e.runsAfterRetry(ctx, task)
	if err != nil {
		return 0, err
	}
	runs = currentAttemptRuns(runs, task.Attempt)
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if !store.AttemptExecutionRoot(run) {
			continue
		}
		if run.Status != "failed" {
			return 0, nil
		}
		_, eligible, err := e.attemptAdviceSource(ctx, task, run.ID)
		if err != nil || !eligible {
			return 0, err
		}
		applied, err := e.deps.Store.AttemptChoiceApplied(ctx, ref(task), run.ID)
		if err != nil || applied {
			return 0, err
		}
		return run.ID, nil
	}
	return 0, nil
}

func (e *Engine) returnAttempt(ctx context.Context, a *attemptState) outcome {
	choiceOutcome := e.choiceOutcome
	if err := e.answerExecution(ctx, a); err != nil {
		return choiceOutcome(ctx, err)
	}
	event, err := e.deps.Store.RecordAttemptAdvice(ctx, ref(a.task), a.choiceSource, e.deps.Clock.Now())
	if err != nil {
		return choiceOutcome(ctx, err)
	}
	if a.choiceAdmission {
		event, err = e.deps.Store.StartAttemptAdvice(ctx, ref(a.task), a.choiceSource, a.choiceGeneration, e.deps.Clock.Now())
	} else {
		event, err = e.deps.Store.LatestAttemptAdvice(ctx, ref(a.task), a.choiceSource)
	}
	if err != nil {
		return choiceOutcome(ctx, err)
	}
	for {
		if err := e.choiceAuthority(ctx, a, event); err != nil {
			return choiceOutcome(ctx, err)
		}
		child, err := e.attemptAdviceRequest(ctx, a, a.choiceSource, event)
		if err != nil {
			return choiceOutcome(ctx, err)
		}
		var choice struct {
			Verdict string `json:"verdict"`
		}
		if err := json.Unmarshal([]byte(child.Result), &choice); err != nil {
			return choiceOutcome(ctx, err)
		}
		if choice.Verdict != "human" {
			return choiceOutcome(ctx, e.applyAttemptChoice(ctx, a, child, choice.Verdict))
		}
		a.runID = a.choiceSource
		expired, err := e.waitHumanAnswer(ctx, a)
		if err != nil {
			return choiceOutcome(ctx, err)
		}
		if expired {
			return outcome{event: graph.Event{Kind: graph.AnswerWaitExpired}}
		}
		event, err = e.deps.Store.ContinueAttemptAdvice(ctx, ref(a.task), a.choiceSource, child.ID, a.choiceGeneration, e.deps.Clock.Now())
		if err != nil {
			return choiceOutcome(ctx, err)
		}
	}
}

// Applying a choice is already atomic in Store; collection must not apply a second transition.
func (e *Engine) choiceOutcome(ctx context.Context, err error) outcome {
	if err != nil && choiceInterrupted(ctx, err) {
		return outcome{event: graph.Event{Kind: graph.AttemptFailed, Failure: graph.Interrupted, MaxAttempts: e.settings().Limits.MaxAttempts}}
	}
	return outcome{choice: true, err: err}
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

func (e *Engine) applyAttemptChoice(ctx context.Context, a *attemptState, child store.Run, verdict string) error {
	decisions, err := e.deps.Store.Decisions(ctx, ref(a.task))
	if err != nil {
		return err
	}
	for _, decision := range decisions {
		if decision.RunID != child.ID {
			continue
		}
		if verdict == "split" {
			return e.applyAttemptSplit(ctx, ref(a.task), a.choiceSource, decision.Seq)
		}
		if verdict != "continue" {
			return fmt.Errorf("unknown attempt choice %q", verdict)
		}
		state, err := e.deps.Store.TaskExecution(ctx, ref(a.task))
		if err != nil {
			return err
		}
		if _, err := e.modelSettings(ctx, "implement"); err != nil {
			return err
		}
		plan, err := e.nextModelTurn(ctx, a, a.choiceSource, decision.Seq, state.Generation)
		if err != nil {
			return err
		}
		return e.withDecisionLock(ctx, ref(a.task), func() error {
			if _, err := e.publishDecisions(ctx, ref(a.task)); err != nil {
				return err
			}
			return e.deps.Store.ApplyAttemptContinue(ctx, ref(a.task), a.choiceSource, decision.Seq, plan, e.deps.Clock.Now())
		})
	}
	return fmt.Errorf("attempt choice has no recorded decision")
}
