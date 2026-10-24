package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/lang"
)

func runtimePath(project, name string) string {
	return filepath.Join(project, ".theora", "runtime", name)
}

func checkParent(project string) error {
	state, err := readRunState(project)
	if err != nil {
		return err
	}
	var parent parentState
	if raw := state["parent"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &parent); err != nil {
			return err
		}
	}
	if parent.PID > 0 && parent.PID != os.Getpid() && processAlive(parent.PID) {
		return fmt.Errorf(lang.Text(lang.Current(), "이미 실행 중인 theora run(pid %d). theora가 아니면 .theora/data/run.state의 parent.pid를 0으로 고친 뒤 다시 실행하라"), parent.PID)
	}
	return nil
}

func clearParentPID(project string) error {
	state, err := readRunState(project)
	if err != nil {
		return err
	}
	var parent parentState
	if json.Unmarshal(state["parent"], &parent) != nil || parent.PID != os.Getpid() {
		return nil
	}
	parent.PID = 0
	return writeParentState(project, parent)
}

func clearOldStop(project string, started time.Time) error {
	path := runtimePath(project, "stop")
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.ModTime().Before(started) {
		return os.Remove(path)
	}
	return nil
}

func parentHalt(ctx context.Context, project string) (string, error) {
	if ctx.Err() != nil {
		return "user", nil
	}
	stop, err := takeStop(project)
	if err != nil {
		return "exit", err
	}
	if stop {
		return "user", nil
	}
	return "", nil
}

func recordParentStop(ctx context.Context, project string, clock engine.Clock, state parentState, reason string, err error) error {
	var decision *engine.ErrMaestroResult
	if ctx.Err() != nil {
		reason = "user"
	} else if errors.As(err, &decision) && decision.Action != "restart" {
		reason = "maestro"
	}
	state.StoppedAt = clock.Now().UTC().Format(time.RFC3339Nano)
	state.StopReason = reason
	return writeParentState(project, state)
}

func takeStop(project string) (bool, error) {
	err := os.Remove(runtimePath(project, "stop"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func writeRuntimeSignal(project, name string) error {
	path := runtimePath(project, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, nil, 0600)
}
