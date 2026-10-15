package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

type controlResult struct {
	Control store.RunControl `json:"control"`
	Child   int              `json:"child"`
}

func controlRun(ctx context.Context, s *store.Store, project, wake, action, target string) (controlResult, error) {
	var result controlResult
	if _, err := fmt.Sscanf(uiRunState(project), "running %d", &result.Child); err != nil {
		return result, errors.New("엔진이 꺼져 있다")
	}
	from, err := s.RunControl(ctx)
	if err != nil {
		return result, err
	}
	c := store.RunControl{}
	switch action {
	case "start":
		c.Mode = store.ControlRunning
	case "until":
		c.Mode, c.Target = store.ControlUntil, target
	case "stop":
		c.Mode = store.ControlDraining
		if from.Mode == store.ControlStopped || from.Mode == store.ControlDraining {
			c = from
		}
	case "halt":
		c.Mode = store.ControlStopped
	default:
		return result, fmt.Errorf("unknown run control action %q", action)
	}
	changed, err := s.SetRunControl(ctx, c, &from)
	if err != nil {
		return result, err
	}
	if !changed {
		return result, errors.New("실행 상태가 바뀌었습니다. 다시 요청하세요")
	}
	result.Control = c
	if action == "halt" {
		if err := writeRuntimeSignal(project, "halt"); err != nil {
			return result, err
		}
	} else {
		result.Child = 0
	}
	connectProjectWake(project, wake)
	return result, nil
}

func controlLine(c store.RunControl) string {
	name := map[string]string{store.ControlStopped: "정지", store.ControlRunning: "실행 중", store.ControlUntil: "여기까지 실행 중", store.ControlDraining: "종료 중"}[c.Mode]
	if c.Target != "" {
		name += " (" + c.Target + ")"
	}
	return "실행 상태: " + name
}

func controlTarget(target string) bool {
	parts := strings.Split(target, "/")
	if len(parts) > 2 {
		return false
	}
	for _, part := range parts {
		if len(part) < 1 || len(part) > 40 {
			return false
		}
		for i, c := range part {
			if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || i > 0 && c == '-' {
				continue
			}
			return false
		}
	}
	return true
}

func runControlCommand(ctx context.Context, a arguments, project string, out io.Writer, limit time.Duration) (code int, err error) {
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	defer func() { err = errors.Join(err, s.Close()); code = resultCode(err) }()
	action, target := a.command, ""
	if len(a.values) > 0 {
		action, target = "until", a.values[0]
	}
	if a.now {
		action = "halt"
	}
	result, err := controlRun(ctx, s, project, a.wakeAt, action, target)
	if err != nil {
		return 1, err
	}
	if a.now {
		if err := waitControlHalt(ctx, s, project, result.Child, limit); err != nil {
			return 1, err
		}
	}
	_, err = fmt.Fprintln(out, controlLine(result.Control))
	return resultCode(err), err
}

func waitControlHalt(ctx context.Context, s *store.Store, project string, child int, limit time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for ctx.Err() == nil {
		state, err := consoleEngine(ctx, project)
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			return err
		}
		c, err := s.RunControl(ctx)
		if ctx.Err() != nil {
			break
		}
		if err != nil {
			return err
		}
		if state["pid"] != child && state["state"] == "running" && state["restarting"] == false && c.Mode == store.ControlStopped {
			return nil
		}
		if err := (clock{}).Wait(ctx, 100*time.Millisecond); err != nil {
			break
		}
	}
	return fmt.Errorf("긴급종료가 아직 끝나지 않았습니다 (자식 pid %d)", child)
}
