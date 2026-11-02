package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type parentRestartRequired struct{}

func (parentRestartRequired) Error() string {
	return lang.Text(lang.Current(), "엔진을 다시 켜야 합니다")
}

func writeChildControl(ctx context.Context, project string, a arguments) (code int, err error) {
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	defer func() {
		err = errors.Join(err, s.Close())
		if err != nil && code == 0 {
			code = 1
		}
	}()
	err = writeExecutionColdStart(ctx, s, a)
	if err != nil {
		return 1, err
	}
	return 0, nil
}

func readBinaryRevision(ctx context.Context, binary string) (string, error) {
	info, err := os.Lstat(binary)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("binary must be a regular file")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "version")
	output := childStderr{out: io.Discard}
	cmd.Stdout, cmd.Stderr = &output, io.Discard
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("read binary revision: %w", err)
	}
	return binaryVersion(string(output.data))
}

func checkChildExecution(_ context.Context, _ string) error {
	root, err := engineRoot()
	if err != nil {
		return err
	}
	parent, err := readParentState()
	if err != nil {
		return err
	}
	if parent.PID <= 0 || !processAlive(parent.PID) {
		state, err := readEngineState()
		if err != nil {
			return err
		}
		state["parent_restart_required"] = json.RawMessage("true")
		delete(state, "parent")
		if err := writeChildState(root, state); err != nil {
			return err
		}
		return parentRestartRequired{}
	}
	return nil
}

// The lock orders cold-start reset with console comparison Goal control.
func lockExecutionControl(ctx context.Context, project string) (func() error, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	release, err := codex.LockFile(ctx, filepath.Join(project, ".theora", "data", "execution-control.lock"))
	if err != nil {
		return nil, fmt.Errorf("execution control is busy; retry /execution: %w", err)
	}
	return release, nil
}

func writeExecutionColdStart(ctx context.Context, s *store.Store, a arguments) error {
	generation, err := s.ResetExecution(ctx)
	if err != nil {
		return err
	}
	return selectExecutionColdStart(ctx, s, a, generation)
}

func selectExecutionColdStart(ctx context.Context, s *store.Store, a arguments, generation int64) error {
	if !a.start {
		return nil
	}
	request := store.ExecutionRequest{Action: "start", Scope: "project", ExpectedGeneration: generation}
	_, err := s.SelectExecution(ctx, request)
	return err
}

func childColdDone(state map[string]json.RawMessage) (int, error) {
	var done int
	if len(state["cold_done"]) == 0 {
		return done, nil
	}
	err := json.Unmarshal(state["cold_done"], &done)
	return done, err
}

func writeChildState(project string, state map[string]json.RawMessage) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode run.state: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Join(project, ".theora", "data")
	path := filepath.Join(dir, "run.state")
	before, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read run.state: %w", err)
	}
	if bytes.Equal(before, data) {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "child-state-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return err
	}
	sendChange(project, []string{"run.state"})
	return nil
}
