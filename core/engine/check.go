package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

// Persist before done so initialization can finish the Task without losing its request.
func (e *Engine) requestCheck(ctx context.Context, task graph.Task, run int64, head string) error {
	if task.Status == graph.Done {
		return nil
	}
	tasks, err := e.deps.Store.Tasks(ctx, task.GoalID)
	if err != nil {
		return err
	}
	for _, other := range tasks {
		if other.ID != task.ID && other.Status != graph.Done {
			return nil
		}
	}
	reason := "checker off"
	if e.settings().Roles.Checker.Provider != "" {
		goal, err := e.deps.Store.Goal(ctx, task.GoalID)
		if err != nil {
			return err
		}
		fix, err := e.deps.Store.IsCheckFix(ctx, task.GoalID)
		if err != nil {
			return err
		}
		reason = "no design"
		if goal.Design != "" || fix {
			_, err := e.deps.Git.FileAt(ctx, head, "theora.check.json")
			if err == nil {
				return e.deps.Store.RequestCheck(ctx, run, task.GoalID, e.deps.Clock.Now())
			}
			if !errors.Is(err, gitops.ErrFileNotFound) {
				return fmt.Errorf("read landing check definition: %w", err)
			}
			reason = "no definition"
		}
	}
	e.deps.Logger.Info("landing check: none " + task.GoalID + " " + reason)
	return nil
}
