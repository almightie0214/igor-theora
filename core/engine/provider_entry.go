package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// providerEntry continues a ready task after provider_unavailable or
// provider_rejected (§17.16). A restoration error is logged and the caller
// prepares the same attempt.
func (e *Engine) providerEntry(ctx context.Context, task graph.Task) (*attemptState, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(task), &task.Attempt)
	if err != nil {
		return nil, err
	}
	runs = taskAttemptRuns(runs)
	if len(runs) == 0 || !providerFailure(runs[len(runs)-1]) {
		return nil, nil
	}
	continued, err := e.restartAttempt(ctx, task)
	if err != nil {
		e.deps.Logger.Warn("provider entry reset", "task", task.GoalID+"/"+task.ID, "attempt", task.Attempt, "reason", err.Error())
		return nil, nil
	}
	return continued, nil
}

func providerFailure(run store.Run) bool {
	return run.Failure == graph.ProviderUnavailable || run.Failure == graph.ProviderRejected
}
