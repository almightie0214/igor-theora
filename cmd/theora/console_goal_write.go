package main

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleGoalAddWriteRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/goal/add", false, true, consoleRouteBody{media: "application/json", limit: 64 * 1024},
		func(c *consoleControl, ctx context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
			return c.goal(ctx, data, target)
		})}
}

func registerGoalCard(ctx context.Context, project string, issues *goalIssues, s *store.Store, data []byte) (string, error) {
	goal, tasks, edges, err := graph.ParseGoalSpec(data)
	if err != nil {
		return "", goalSpecError(ctx, project, data, err)
	}
	var warning bytes.Buffer
	err = issueService(project, issues).register(ctx, s, goal, tasks, edges, &warning)
	text := strings.TrimSpace(warning.String())
	if err != nil && text != "" {
		err = errors.Join(err, errors.New(text))
	}
	return text, err
}

func (c *consoleControl) goal(ctx context.Context, data []byte, target consoleTarget) (consoleRow, int, error) {
	warning, err := registerGoalCard(ctx, target.Path, c.issues, target.Store, data)
	if err != nil {
		var invalid *graph.SpecError
		if errors.As(err, &invalid) {
			return nil, 400, err
		}
		var exists *goalExistsError
		if errors.As(err, &exists) {
			return nil, 409, err
		}
		var constraint interface{ Code() int }
		if errors.As(err, &constraint) && (constraint.Code() == 1555 || constraint.Code() == 2067) {
			return nil, 409, err
		}
		return nil, 500, err
	}
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{"warning": warning}, 200, nil
}
