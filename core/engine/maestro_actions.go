package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

type maestroActions struct {
	ctx    context.Context
	engine *Engine
	task   graph.TaskRef
}

var _ agent.Actions = maestroActions{}

// Serialize store actions with tick snapshots and admission. A close cannot
// invalidate a ready snapshot between its task read and AttemptStarted write.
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

func (a maestroActions) RequestRun(argv []string, reason string) error {
	return a.apply(func() error {
		runs, err := a.engine.deps.Store.MaestroRuns(a.ctx, a.task)
		if err != nil {
			return err
		}
		if len(runs) == 0 || runs[len(runs)-1].Status != "running" {
			return errors.New("request_run requires an active Maestro run")
		}
		return a.engine.deps.Store.RequestRun(a.ctx, a.task, runs[len(runs)-1].ID, argv, reason, "maestro")
	})
}

func (a maestroActions) Answer(text string) error {
	return a.apply(func() error { return a.engine.deps.Store.Answer(a.ctx, a.task, text, "maestro") })
}

func (a maestroActions) GrantBudget(reason string) error {
	return a.apply(func() error { return a.engine.deps.Store.GrantBudget(a.ctx, a.task, reason, "maestro") })
}

func (a maestroActions) Retry(reason string) error {
	return a.apply(func() error {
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
	return a.apply(func() error { return a.engine.deps.Store.AddGoal(a.ctx, goal, tasks, edges) })
}

func (a maestroActions) goalSpecError(data []byte, err error) error {
	var invalid *graph.SpecError
	if !errors.As(err, &invalid) || invalid.Rule != "touches_required" {
		return err
	}
	repo, listErr := a.engine.repo(a.ctx, a.engine.deps.Branch)
	if listErr != nil {
		return fmt.Errorf("%w (cannot open repository for touches candidates)", err)
	}
	head, listErr := repo.Head(a.ctx)
	if listErr != nil {
		return fmt.Errorf("%w (cannot read repository head for touches candidates)", err)
	}
	files, listErr := repo.BaseTreeFiles(a.ctx, head)
	if listErr != nil {
		return fmt.Errorf("%w (cannot list repository head for touches candidates)", err)
	}
	return graph.SuggestTouches(err, data, files)
}

func (a maestroActions) UpdateGoal(data []byte) error {
	goal, _, _, err := graph.ParseGoalSpec(data)
	if err != nil {
		return err
	}
	if goal.ID != a.task.GoalID {
		return fmt.Errorf("update_goal must target this Task's Goal %q", a.task.GoalID)
	}
	return a.apply(func() error {
		_, err := a.engine.deps.Store.UpdateGoal(a.ctx, data, "maestro")
		return err
	})
}
