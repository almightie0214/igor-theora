package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/engine"
)

func runtimePath(project, name string) string {
	return filepath.Join(project, ".theora", "runtime", name)
}

func clearParentPID(project string) error {
	parent, err := readParentState()
	if err != nil {
		return err
	}
	if parent.PID != os.Getpid() {
		return nil
	}
	parent.PID = 0
	return writeParentState(parent)
}

func clearOldStop(_ string, started time.Time) error {
	root, err := engineRoot()
	if err != nil {
		return err
	}
	path := runtimePath(root, "stop")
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

func recordParentStop(ctx context.Context, project string, clock engine.Clock, state parentState, reason string) error {
	if ctx.Err() != nil {
		reason = "user"
	}
	state.StoppedAt = clock.Now().UTC().Format(time.RFC3339Nano)
	state.StopReason = reason
	return writeParentState(state)
}

func takeStop(_ string) (bool, error) {
	root, err := engineRoot()
	if err != nil {
		return false, err
	}
	err = os.Remove(runtimePath(root, "stop"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func writeRuntimeSignal(project, name string) error {
	if name == "stop" || name == "quota" || name == "halt" {
		root, err := engineRoot()
		if err != nil {
			return err
		}
		project = root
	}
	path := runtimePath(project, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, nil, 0600)
}
