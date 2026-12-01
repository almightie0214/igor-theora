package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) checkGoalBudget(ctx context.Context, task graph.TaskRef) (bool, error) {
	limit := e.settings().Limits.GoalBudgetUSD
	if limit == 0 {
		return false, nil
	}
	control, err := e.deps.Store.ExecutionControl(ctx)
	if err != nil {
		return false, err
	}
	spend, err := e.deps.Store.GoalSpendUSD(ctx, task.GoalID)
	if err != nil || spend < limit {
		return false, err
	}
	reason := fmt.Sprintf("Goal %s paused: recorded spend $%.6f reached goal_budget_usd $%.6f. Inspect usage and adjust the budget before explicitly starting again.", task.GoalID, spend, limit)
	err = e.deps.Store.StopGoalForBudget(ctx, task, control.Generation, reason, e.deps.Clock.Now())
	if errors.Is(err, store.ErrExecutionGeneration) {
		e.Wake()
		return true, nil // Re-evaluate next tick; do not overwrite a newer human command.
	}
	if err != nil {
		return false, err
	}
	e.deps.Logger.Warn(reason)
	e.Wake()
	return true, e.stopTasks(ctx)
}

func (e *Engine) checkSplitLimit(ctx context.Context, task graph.TaskRef, source int64) error {
	limit := e.settings().Limits.MaxSplitDepth
	if limit == 0 {
		return nil
	}
	control, err := e.deps.Store.ExecutionControl(ctx)
	if err != nil {
		return err
	}
	count, applied, err := e.deps.Store.GoalSplitUsage(ctx, task.GoalID, source)
	if err != nil || applied || count < limit {
		return err
	}
	reason := fmt.Sprintf("Goal %s reached max_split_depth %d (%d applied splits). Task paused for human inspection and takeover.", task.GoalID, limit, count)
	err = e.deps.Store.StopTaskForSplitLimit(ctx, task, source, control.Generation, reason, e.deps.Clock.Now())
	e.Wake()
	if err != nil && !errors.Is(err, store.ErrExecutionGeneration) {
		return err
	}
	return store.ErrTaskInputStopped
}
