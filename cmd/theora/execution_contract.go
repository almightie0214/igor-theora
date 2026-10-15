package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

// Preparation advertises the boundary, not permission to activate a database.
// Only execution-activate may connect a 0 -> 1 writer to parent cold startup.
const executionParentContract = 1
const executionChildContract = 1
const executionActivationReady = false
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

func checkExecutionColdStart(project string) error {
	data, err := os.ReadFile(filepath.Join(project, ".theora", "data", "run.lock"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return fmt.Errorf("cannot verify execution child lock")
	}
	if processAlive(pid) {
		return fmt.Errorf("execution child pid %d is still running; stop it before starting a new parent", pid)
	}
	return nil
}

func checkChildExecution(ctx context.Context, project string) error {
	contract, err := projectExecutionContract(ctx, project)
	if errors.Is(err, os.ErrNotExist) {
		return nil // An old parent can replace a child before its first store open.
	}
	if err != nil {
		return err
	}
	if contract == 0 {
		return nil // Child replacement never activates or resets execution intent.
	}
	state, err := readRunState(project)
	if err != nil {
		return err
	}
	var parent parentState
	if err := json.Unmarshal(state["parent"], &parent); err != nil {
		return fmt.Errorf("read execution parent: %w", err)
	}
	if contract > executionChildContract || parent.ExecutionContract < contract || parent.PID <= 0 || !processAlive(parent.PID) {
		return fmt.Errorf("execution contract %d requires a supported running parent; restart theora run", contract)
	}
	return nil
}

func checkParentChild(ctx context.Context, project, binary string, opts parentOptions) error {
	contract, err := projectExecutionContract(ctx, project)
	if err != nil {
		return err
	}
	return checkExecutionBinary(ctx, binary, contract, opts)
}

func checkExecutionBinary(ctx context.Context, binary string, contract int, opts parentOptions) error {
	probe := opts.support
	if probe == nil {
		probe = readExecutionSupport
	}
	support, err := probe(ctx, binary)
	if err != nil {
		return fmt.Errorf("child %s: %w", binary, err)
	}
	if support.Child < contract {
		return fmt.Errorf("child %s supports execution contract %d, database requires %d", binary, support.Child, contract)
	}
	return nil
}

// This path is owned by a newly invoked parent, never by runEngine or next.
// Contract 0 intentionally keeps the existing command/admission/UI behavior.
func writeExecutionColdStart(ctx context.Context, s *store.Store, a arguments) error {
	generation, err := s.ResetExecution(ctx)
	if err != nil {
		return err
	}
	request := store.ExecutionRequest{Action: "start", Scope: "project", ExpectedGeneration: generation}
	if a.until != "" {
		request.Target = a.until
		request.Scope = "goal"
		if strings.Contains(a.until, "/") {
			request.Scope = "task"
		}
	} else if !a.start {
		return nil
	}
	_, err = s.SelectExecution(ctx, request)
	return err
}
