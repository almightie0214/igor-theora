package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// Execution control and the supervisor protocol are independent contracts.
const executionParentContract = 1
const executionChildContract = 1
const executionActivationReady = true
const executionContractCommand = "__execution-contract"

type executionSupport struct {
	Parent   int  `json:"parent"`
	Child    int  `json:"child"`
	Activate bool `json:"activate"`
}

func executionSupportCommand(out io.Writer) int {
	err := json.NewEncoder(out).Encode(executionSupport{executionParentContract, executionChildContract, executionActivationReady})
	return resultCode(err)
}

func readExecutionSupport(ctx context.Context, binary string) (executionSupport, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, executionContractCommand)
	var output childStderr
	output.out = io.Discard
	cmd.Stdout, cmd.Stderr = &output, io.Discard
	if err := cmd.Run(); err != nil {
		return executionSupport{}, fmt.Errorf("read binary execution contract: %w", err)
	}
	var support executionSupport
	if err := decodeConsole(output.data, &support); err != nil {
		return support, fmt.Errorf("decode binary execution contract: %w", err)
	}
	if support.Child < 0 || support.Parent < 1 {
		return support, fmt.Errorf("invalid binary execution contract")
	}
	return support, nil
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
	if parent.Protocol < 3 || parent.PID <= 0 || !processAlive(parent.PID) {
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

// Project activation and control requests share this lock; engine.lock has process scope.
func lockExecutionControl(ctx context.Context, project string) (func() error, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	release, err := codex.LockFile(ctx, filepath.Join(project, ".theora", "data", "execution-control.lock"))
	if err != nil {
		return nil, fmt.Errorf("execution contract control is busy; retry /execution: %w", err)
	}
	return release, nil
}

func activateParentExecution(ctx context.Context, project string, s *store.Store) (int64, error) {
	dir := filepath.Join(project, ".theora", "backups")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return 0, err
	}
	file, err := os.CreateTemp(dir, "execution-0-*.sqlite3")
	if err != nil {
		return 0, err
	}
	if err := file.Close(); err != nil {
		return 0, err
	}
	return s.ActivateExecution(ctx, file.Name())
}

// Only a cold-start child resets execution selection.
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
