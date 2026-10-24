package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type controlResult struct {
	Control store.RunControl `json:"control"`
	Child   int              `json:"child"`
}

// The caller owns the execution contract lock through all old control effects.
func applyRunControl(ctx context.Context, s *store.Store, project, wake, action, target string) (controlResult, error) {
	var result controlResult
	if _, err := fmt.Sscanf(uiRunState(project), "running %d", &result.Child); err != nil {
		return result, errors.New(lang.Text(lang.Current(), "엔진이 꺼져 있다"))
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
		return result, errors.New(lang.Text(lang.Current(), "실행 상태가 바뀌었습니다. 다시 요청하세요"))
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
	code := lang.Current()
	name := map[string]string{store.ControlStopped: lang.Text(code, "정지"), store.ControlRunning: lang.Text(code, "실행 중"), store.ControlUntil: lang.Text(code, "여기까지 실행 중"), store.ControlDraining: lang.Text(code, "종료 중")}[c.Mode]
	if c.Target != "" {
		name += " (" + c.Target + ")"
	}
	return lang.Text(code, "실행 상태: ") + name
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
	defer func() {
		err = errors.Join(err, s.Close())
		if code == 0 {
			code = resultCode(err)
		}
	}()
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return 1, err
	}
	if control.Contract == 1 {
		if a.nowSet || a.now {
			return 2, errors.New(lang.Text(lang.Current(), "stop --now는 제거되었습니다. stop [goal[/task]]을 사용하세요"))
		}
		scope, target := "project", ""
		if len(a.values) > 0 {
			target, scope = a.values[0], "goal"
			if strings.Contains(target, "/") {
				scope = "task"
			}
		}
		return executionCommand(ctx, s, project, scope, a.command, target, out)
	}
	if a.command == "stop" && len(a.values) > 0 {
		return 2, errors.New(lang.Text(lang.Current(), "계약 0의 stop은 대상을 받지 않습니다"))
	}
	action, target := a.command, ""
	if len(a.values) > 0 {
		action, target = "until", a.values[0]
	}
	if a.now {
		action = "halt"
	}
	result, err := controlRun(ctx, s, project, a.wakeAt, action, target)
	if err != nil {
		return oldControlCode(err), err
	}
	if a.now {
		if err := waitControlHalt(ctx, s, project, result.Child, limit); err != nil {
			return 1, err
		}
	}
	_, err = fmt.Fprintln(out, controlLine(result.Control))
	return resultCode(err), err
}

// Shares source, generation, launch, and wake with POST /execution; the response acknowledges intent, not completion (§10.1).
func executionCommand(ctx context.Context, s *store.Store, project, scope, action, target string, out io.Writer) (int, error) {
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return 1, err
	}
	source, err := consoleProjectSources(project).resolve("")
	if err != nil {
		return 1, err
	}
	c := newConsoleControl(ctx, project, "", newConsoleSignals())
	value, status, err := c.execute(ctx, consoleExecutionInput{Project: source.ID, Scope: scope, Action: action, Target: &target, Expected: &control.Generation})
	if err != nil {
		code := 1
		if status == 400 {
			code = 2
		}
		return code, fmt.Errorf("%s %s %s (accepted=%v, generation=%v): %w", scope, action, target, value["accepted"], value["generation"], err)
	}
	label := target
	if scope == "project" {
		label = source.Name
	}
	code := lang.Current()
	state := lang.Text(code, "시작 요청")
	if action == "stop" {
		state = lang.Text(code, "종료 요청 (중단·정리 확인 중)")
	}
	_, err = fmt.Fprintf(out, lang.Text(code, "%s: %s %s · 명령 세대 %v\n"), state, scope, label, value["generation"])
	return resultCode(err), err
}

func executionRunFlags(ctx context.Context, a arguments, project string) error {
	if !a.untilSet && a.until == "" {
		return nil
	}
	contract, err := projectExecutionContract(ctx, project)
	if errors.Is(err, os.ErrNotExist) {
		return nil // A new contract-0 project has no database yet.
	}
	if err != nil {
		return err
	}
	if contract == 1 {
		return errors.New(lang.Text(lang.Current(), "--until은 제거되었습니다. start [goal[/task]]을 사용하세요"))
	}
	return nil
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
	return fmt.Errorf(lang.Text(lang.Current(), "긴급종료가 아직 끝나지 않았습니다 (자식 pid %d)"), child)
}
