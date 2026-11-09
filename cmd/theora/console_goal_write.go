package main

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleGoalAddWriteRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/goal/add", false, true, consoleRouteBody{media: "application/json", limit: 16 * 1024 * 1024},
		func(c *consoleControl, ctx context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
			return c.goal(ctx, data, target)
		})}
}

func registerGoalCard(ctx context.Context, project string, s *store.Store, data []byte) error {
	goal, tasks, edges, err := graph.ParseGoalSpec(data)
	if err != nil {
		return goalSpecError(ctx, project, data, err)
	}
	if err := engine.CheckGateRunnable(project); err != nil {
		return err
	}
	return s.AddGoal(ctx, goal, tasks, edges)
}

func (c *consoleControl) goal(ctx context.Context, data []byte, target consoleTarget) (consoleRow, int, error) {
	err := registerGoalCard(ctx, target.Path, target.Store, data)
	if err != nil {
		var invalid *graph.SpecError
		if errors.As(err, &invalid) || errors.Is(err, engine.ErrGateUnrunnable) {
			return nil, 400, err
		}
		var constraint interface{ Code() int }
		if errors.As(err, &constraint) && (constraint.Code() == 1555 || constraint.Code() == 2067) {
			return nil, 409, err
		}
		return nil, 500, err
	}
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{}, 200, nil
}
