package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/store"

	"github.com/almightie0214/igor-theora/core/graph"
)

type attemptChoiceReadError struct{ error }

func (e *attemptChoiceReadError) Unwrap() error { return e.error }

func (e *Engine) choiceEntryError(task graph.Task, err error) error {
	var choice *attemptChoiceReadError
	if !errors.As(err, &choice) {
		return err
	}
	e.deps.Logger.Warn("attempt choice admission", "task", task.GoalID+"/"+task.ID, "reason", err.Error())
	return nil
}

func (e *Engine) choiceCandidates(ctx context.Context, candidates []graph.TaskRef) []graph.TaskRef {
	var out []graph.TaskRef
	for _, r := range candidates {
		task, err := e.deps.Store.Task(ctx, r)
		if err == nil {
			_, err = e.attemptReturnEntry(ctx, task)
		}
		if err != nil {
			e.deps.Logger.Warn("attempt choice candidate", "task", r.GoalID+"/"+r.ID, "reason", err.Error())
			continue
		}
		a := e.continued[taskKey{r.GoalID, r.ID}]
		if a != nil && a.choiceBlocked {
			state, err := e.deps.Store.TaskExecution(ctx, r)
			if err != nil || state.Generation == a.choiceGeneration {
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

func (e *Engine) choiceAuthority(ctx context.Context, a *attemptState, advice store.AttemptAdvice) error {
	if a.job != nil || a.choiceAdmission {
		state, err := e.deps.Store.TaskExecution(ctx, ref(a.task))
		if err != nil {
			return err
		}
		if !state.Selected {
			return &agent.RunError{Failure: string(graph.Interrupted), Cause: store.ErrTaskInputStopped}
		}
		if state.Generation != a.choiceGeneration {
			return fmt.Errorf("failure judgment admission changed")
		}
	}
	children, err := e.deps.Store.LaneRuns(ctx, a.choiceSource)
	if err != nil {
		return err
	}
	for _, child := range children {
		if child.Status != "succeeded" {
			continue
		}
		var result struct {
			Request int64  `json:"request_id"`
			Verdict string `json:"verdict"`
		}
		if err := json.Unmarshal([]byte(child.Result), &result); err != nil {
			return err
		}
		if result.Request != advice.SourceRun || result.Verdict != "human" {
			continue
		}
		decisions, err := e.deps.Store.Decisions(ctx, ref(a.task))
		if err != nil {
			return err
		}
		body, err := json.Marshal(advice)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(decisions, func(decision store.Decision) bool {
			return decision.RunID == child.ID && decision.Situation == string(body)
		}) {
			return nil
		}
	}
	return e.deps.Store.AttemptChoiceCurrent(ctx, ref(a.task), a.choiceSource)
}

func (e *Engine) choiceReturned(key taskKey, j *job, out outcome) bool {
	if e.stopping || j.userStop {
		return false
	}
	stopped := out.err == nil && out.event.Failure == graph.Interrupted && j.state != nil && j.state.choiceSource != 0
	if !stopped && (!out.choice || out.err == nil) {
		return false
	}
	delete(e.active, key)
	if j.state != nil {
		a := j.state
		// The worker observed stop; only a new command generation may admit its source again.
		a.choiceBlocked = stopped || failure(out.err) != graph.ProviderUnavailable && failure(out.err) != graph.ProviderRejected
		e.continued[key] = a
	}
	if out.err != nil {
		e.deps.Logger.Warn("attempt choice pending", "task", key.goal+"/"+key.task, "reason", out.err.Error())
	}
	return true
}

func (e *Engine) choiceStart(ctx context.Context, a *attemptState) (bool, error) {
	if a == nil || !a.choiceBlocked {
		return true, nil
	}
	state, err := e.deps.Store.TaskExecution(ctx, ref(a.task))
	if err != nil || state.Generation == a.choiceGeneration {
		return false, err
	}
	next, err := e.attemptReturnEntry(ctx, a.task)
	if err != nil || next == nil {
		return false, err
	}
	*a = *next
	return true, nil
}

// Only selected exhausted failures enter judgment; close, input and budget blocks stay put.
func (e *Engine) returnBlockedAttempts(ctx context.Context) error {
	tasks, _, err := e.graph(ctx)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.Status != graph.Blocked || !graph.ConsumesAttempt(graph.Failure(task.BlockedReason), false) {
			continue
		}
		selected, err := e.executionSelected(ctx, ref(task))
		if err != nil {
			return err
		}
		if !selected {
			continue
		}
		source, err := e.attemptFailureSource(ctx, task)
		if err != nil {
			e.deps.Logger.Warn("past attempt choice", "task", task.GoalID+"/"+task.ID, "reason", err.Error())
			continue
		}
		if source == 0 {
			continue
		}
		if err := e.deps.Store.QueueAttemptAdvice(ctx, ref(task), source, e.deps.Clock.Now()); err != nil && err != store.ErrTaskInputStopped {
			return err
		}
	}
	return nil
}
