package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func controlTarget(target string) bool {
	if goal, task, ok := strings.Cut(target, "/"); ok {
		return !strings.Contains(task, "/") && isGoalArgFormat(goal) && isTaskArgFormat(task)
	}
	return seqNumberPattern.MatchString(target)
}

func runControlCommand(ctx context.Context, a arguments, project string, out io.Writer) (code int, err error) {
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
	scope, target := "project", ""
	if len(a.values) > 0 {
		numbers := goalNumbers(project)
		raw := a.values[0]
		if strings.Contains(raw, "/") || isTaskArgFormat(raw) {
			ref, err := resolveTaskArg(ctx, s, numbers, raw)
			if err != nil {
				return commandCode(err), err
			}
			scope, target = "task", ref.GoalID+"/"+ref.ID
		} else {
			id, err := resolveGoalArg(ctx, s, numbers, raw)
			if err != nil {
				return commandCode(err), err
			}
			scope, target = "goal", id
		}
	}
	return executionCommand(ctx, s, project, scope, a.command, target, out)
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
	c := newConsoleControl(ctx, project, "", newConsoleSignals(ctx))
	value, status, err := c.execute(ctx, consoleTarget{Path: project, Store: s}, consoleExecutionInput{Project: source.ID, Scope: scope, Action: action, Target: &target, Expected: &control.Generation})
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
