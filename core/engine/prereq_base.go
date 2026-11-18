package engine

import (
	"context"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type prerequisitePair struct{ base, commit string }

// The Store owns the execution interval; the engine adds only immutable Git ancestry.
func (e *Engine) prerequisitesMissing(ctx context.Context, task graph.Task) (bool, error) {
	if task.Compare != "" || task.ID == "goal-review" {
		return false, nil
	}
	state, err := e.deps.Store.ExecutionPrerequisites(ctx, ref(task))
	if err != nil || len(state.Prerequisites) == 0 {
		return false, err
	}
	if state.Stale {
		return true, nil
	}
	for _, dep := range state.Prerequisites {
		if dep.Status != graph.Done {
			return true, nil
		}
		// Reverts start from the target range; head sync incorporates prerequisite changes.
		if task.Reverts != "" || state.Base == "" {
			continue
		}
		included, err := e.prerequisiteIncluded(ctx, state.Base, dep.MergedCommit)
		if err != nil || !included {
			return !included, err
		}
	}
	return false, nil
}

func (e *Engine) prerequisiteIncluded(ctx context.Context, base, commit string) (bool, error) {
	key := prerequisitePair{base, commit}
	if included, ok := e.prerequisiteCommits[key]; ok {
		return included, nil
	}
	included, err := e.deps.Git.IsAncestor(ctx, commit, base)
	if err != nil {
		return false, err
	}
	if e.prerequisiteCommits == nil {
		e.prerequisiteCommits = make(map[prerequisitePair]bool)
	}
	e.prerequisiteCommits[key] = included
	return included, nil
}

// Lost choice authority retires prerequisite- or claim-invalidated executions.
// Other write and cleanup failures must still reach collection, including joins.
func (e *Engine) attemptChoiceOutcome(parent context.Context, a *attemptState, err error) outcome {
	if changedChoiceSource(err) && a.compare == nil && a.task.ID != "goal-review" {
		ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
		defer cancel()
		state, readErr := e.deps.Store.ExecutionPrerequisites(ctx, ref(a.task))
		if readErr != nil {
			return outcome{err: errors.Join(err, readErr)}
		}
		restart := len(state.Prerequisites) != 0
		if !restart {
			restart, readErr = e.deps.Store.ClaimRestartSince(ctx, ref(a.task), a.task.Attempt)
			if readErr != nil {
				return outcome{err: errors.Join(err, readErr)}
			}
		}
		if restart {
			return outcome{restartStop: true, event: graph.Event{Kind: graph.AttemptFailed, Failure: graph.Interrupted}}
		}
	}
	return e.choiceOutcome(parent, err)
}

// Demotion shares admission's graph snapshot and leaves paused Tasks untouched.
func (e *Engine) demotePrerequisiteWaits(ctx context.Context, tasks []graph.Task, edges []graph.Edge) error {
	ready := make(map[taskKey]bool)
	for _, r := range graph.Ready(tasks, edges) {
		ready[taskKey{r.GoalID, r.ID}] = true
	}
	for i, task := range tasks {
		if task.Status != graph.ReadyStatus || task.ID == "goal-review" || ready[taskKey{task.GoalID, task.ID}] {
			continue
		}
		if err := e.transition(ctx, task, graph.Event{Kind: graph.DependenciesAdded}); err != nil {
			return err
		}
		tasks[i].Status = graph.Pending
	}
	return nil
}

func changedChoiceSource(err error) bool {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, cause := range joined.Unwrap() {
			if !changedChoiceSource(cause) {
				return false
			}
		}
		return len(joined.Unwrap()) > 0
	}
	if cause := errors.Unwrap(err); cause != nil {
		return changedChoiceSource(cause)
	}
	return errors.Is(err, store.ErrAttemptMoved) || errors.Is(err, store.ErrFailureSourceChanged)
}
