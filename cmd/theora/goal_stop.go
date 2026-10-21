package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

func goalStopCommand(ctx context.Context, s *store.Store, a arguments, out io.Writer) (int, error) {
	id, err := resolveGoalArg(ctx, s, a.values[0])
	if err != nil {
		return commandCode(err), err
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return 1, err
	}
	if control.Contract == 1 && !strings.HasPrefix(id, "theora-compare-") {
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
	g, err := s.Goal(ctx, id)
	if err != nil {
		return 1, err
	}
	connectProjectWake(a.project, a.wakeAt)
	state := "started"
	if stopped {
		state = "stopped"
	}
	_, err = fmt.Fprintf(out, "G-%d %s %s\n", g.Seq, id, state)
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
	// Serialize the contract check and old adapter effects with cold activation.
	lock, err := lockExecutionControl(ctx, target.Path)
	if err != nil {
		return nil, 500, err
	}
	defer func() {
		if failure := closeExecutionControl(lock); failure != nil {
			code, err = 500, errors.Join(err, failure)
		}
	}()
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return nil, 500, err
	}
	if control.Contract == 1 && !strings.HasPrefix(input.Goal, "theora-compare-") {
		return nil, 409, errors.New("execution contract 1 requires /execution; old Goal control is comparison-only")
	}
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
