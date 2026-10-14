package engine

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// resetWatch closes historical runs only; it never creates the reserved task.
func (e *Engine) resetWatch(ctx context.Context) error {
	runs, err := e.deps.Store.OpenRuns(ctx, graph.TaskRef{GoalID: "theora-babysitter", ID: "babysitter"})
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Stage == "watch" && run.Status == "running" {
			err = e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now())
			if err != nil && !errors.Is(err, store.ErrRunAlreadyFinished) {
				return err
			}
		}
	}
	return nil
}
