package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

func consoleGoalStopWriteRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/run/goal", true, true, consoleRouteBody{media: "application/json", limit: 64 * 1024},
		func(c *consoleControl, ctx context.Context, _ string, data []byte, target consoleTarget) (consoleRow, int, error) {
			return c.goalStop(ctx, data, target)
		})}
}

func goalStopCommand(ctx context.Context, s *store.Store, a arguments, out io.Writer) (int, error) {
	numbers := goalNumbers(a.project)
	id, err := resolveGoalArg(ctx, s, numbers, a.values[0])
	if err != nil {
		return commandCode(err), err
	}
	g, err := s.Goal(ctx, id)
	if errors.Is(err, store.ErrGoalNotFound) || store.ReservedGoal(id) {
		return 2, store.ErrGoalUnknown
	}
	if err != nil {
		return 1, err
	}
	if !g.Compare {
		action := strings.TrimPrefix(a.command, "goal ")
		return executionCommand(ctx, s, a.project, "goal", action, id, out)
	}
	stopped := a.command == "goal stop"
	if _, err := s.SetGoalStopped(ctx, id, stopped); err != nil {
		if errors.Is(err, store.ErrGoalUnknown) || errors.Is(err, store.ErrGoalFinished) {
			return 2, err
		}
		return 1, err
	}
	connectProjectWake(a.project, a.wakeAt)
	state := "started"
	if stopped {
		state = "stopped"
	}
	_, err = fmt.Fprintf(out, "%s %s %s\n", numbers.Label(g.Seq), id, state)
	return resultCode(err), err
}

func (c *consoleControl) goalStop(ctx context.Context, data []byte, target consoleTarget) (row consoleRow, code int, err error) {
	s := target.Store
	var input struct {
		Goal   string `json:"goal"`
		Action string `json:"action"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.Goal == "" || (input.Action != "stop" && input.Action != "start") {
		return nil, 400, errors.New("expected goal and action stop|start")
	}
	if store.ReservedGoal(input.Goal) {
		return nil, 404, store.ErrGoalUnknown
	}
	goal, err := s.Goal(ctx, input.Goal)
	if errors.Is(err, store.ErrGoalNotFound) {
		return nil, 404, store.ErrGoalUnknown
	}
	if err != nil {
		return nil, 500, err
	}
	if !goal.Compare {
		return nil, 409, errors.New("Goal control is comparison-only; use /execution for ordinary Goals")
	}
	// Serialize comparison effects with cold reset.
	release, err := lockExecutionControl(ctx, target.Path)
	if err != nil {
		return nil, 500, err
	}
	defer func() {
		if failure := release(); failure != nil {
			code, err = 500, errors.Join(err, failure)
		}
	}()
	stopped := input.Action == "stop"
	if _, err := s.SetGoalStopped(ctx, input.Goal, stopped); err != nil {
		switch {
		case errors.Is(err, store.ErrGoalUnknown):
			return nil, 404, err
		case errors.Is(err, store.ErrGoalFinished):
			return nil, 409, err
		default:
			return nil, 500, err
		}
	}
	c.wakeEngine(target.Path, target.Wake)
	return consoleRow{"goal": input.Goal, "stopped": stopped}, 200, nil
}
