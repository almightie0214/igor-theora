package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

type maestroActions struct {
	ctx            context.Context
	engine         *Engine
	task           graph.TaskRef
	runID, inputID int64
}

var _ agent.Actions = maestroActions{}

// Serialize store actions with tick snapshots so a close cannot invalidate a ready snapshot between the task read and AttemptStarted.
func (a maestroActions) apply(action func() error) error {
	a.engine.mu.Lock()
	defer a.engine.mu.Unlock()
	if err := a.ctx.Err(); err != nil {
		return err
	}
	if err := action(); err != nil {
		return err
	}
	a.engine.Wake()
	return nil
}

func (a maestroActions) Answer(text string) error {
	return a.apply(func() error { return a.engine.deps.Store.Answer(a.ctx, a.task, text, "maestro") })
}

func (a maestroActions) GrantBudget(reason string) error {
	if a.inputID != 0 {
		return a.blockedAction("grant_budget", reason, nil)
	}
	return a.apply(func() error { return a.engine.deps.Store.GrantBudget(a.ctx, a.task, reason, "maestro") })
}

func (a maestroActions) Retry(reason string) error {
	if a.inputID != 0 {
		return a.blockedAction("retry", reason, nil)
	}
	return a.apply(func() error {
		if err := a.checkAttemptChoice(); err != nil {
			return err
		}
		count, err := a.engine.deps.Store.CountMaestroRetries(a.ctx, a.task)
		if err != nil {
			return err
		}
		if count >= 2 {
			return fmt.Errorf("maestro retry limit reached: this Task has already been retried twice")
		}
		return a.engine.deps.Store.Retry(a.ctx, a.task, "maestro", reason)
	})
}

func (a maestroActions) CloseGoal(reason string) error {
	if a.inputID != 0 {
		return a.blockedAction("close_goal", reason, nil)
	}
	return a.apply(func() error {
		_, err := a.engine.deps.Store.CloseGoal(a.ctx, a.task.GoalID, reason, "maestro")
		return err
	})
}

func (a maestroActions) AddGoal(data []byte) error {
	goal, tasks, edges, err := graph.ParseGoalSpec(data)
	if err != nil {
		return a.goalSpecError(data, err)
	}
	if a.inputID != 0 {
		return a.blockedAction("add_goal", "", data)
	}
	return a.apply(func() error { return a.engine.deps.Store.AddGoal(a.ctx, goal, tasks, edges) })
}

func (a maestroActions) goalSpecError(data []byte, err error) error {
	var invalid *graph.SpecError
	if !errors.As(err, &invalid) || invalid.Rule != "touches_required" {
		return err
	}
	head, listErr := a.engine.goalHead(a.ctx, a.task.GoalID)
	if listErr != nil {
		return fmt.Errorf("%w (cannot read repository head for touches candidates)", err)
	}
	files, listErr := a.engine.deps.Git.BaseTreeFiles(a.ctx, head)
	if listErr != nil {
		return fmt.Errorf("%w (cannot list repository head for touches candidates)", err)
	}
	return graph.SuggestTouches(err, data, files)
}

func (a maestroActions) UpdateGoal(data []byte) error {
	patch, err := graph.ParseGoalPatch(data)
	if err != nil {
		return err
	}
	if patch.ID != a.task.GoalID {
		return fmt.Errorf("update_goal must target this Task's Goal %q", a.task.GoalID)
	}
	if a.inputID != 0 {
		return a.blockedAction("update_goal", "", data)
	}
	return a.apply(func() error {
		_, err := a.engine.deps.Store.UpdateGoal(a.ctx, data, "maestro")
		return err
	})
}
