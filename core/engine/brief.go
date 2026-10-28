package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func briefRef() graph.TaskRef { return graph.TaskRef{GoalID: store.BriefGoal, ID: store.BriefTask} }

func (e *Engine) resetBrief(ctx context.Context) error {
	runs, err := e.deps.Store.Runs(ctx, briefRef(), nil)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Stage == "brief" && run.Status == "running" {
			err = e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now())
			if err != nil && !errors.Is(err, store.ErrRunAlreadyFinished) {
				return err
			}
		}
	}
	return nil
}
