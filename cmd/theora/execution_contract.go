package main

import (
	"context"
	"encoding/hex"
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

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// Only a newly invoked supported parent may activate; a child under an old parent keeps contract 0.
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

func checkReplacement(ctx context.Context, binary string, opts parentOptions) (string, error) {
	data, err := os.ReadFile(binary + ".revision")
	if err != nil {
		return "", fmt.Errorf("read replacement revision: %w", err)
	}
	head, _, _ := strings.Cut(string(data), "\n")
	head = strings.TrimSuffix(head, "\r")
	if len(head) != 40 && len(head) != 64 {
		return "", fmt.Errorf("replacement revision is not a full commit id")
	}
	if _, err := hex.DecodeString(head); err != nil {
		return "", fmt.Errorf("replacement revision: %w", err)
	}
	probe := opts.skipSupport
	if probe == nil {
		probe = readRebuildSkip
	}
	return strings.ToLower(head), probe(ctx, binary)
}

func readRebuildSkip(ctx context.Context, binary string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "__rebuild-skip")
	output := childStderr{out: io.Discard}
	cmd.Stdout, cmd.Stderr = &output, io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("read binary rebuild skip support: %w", err)
	}
	if strings.TrimSpace(string(output.data)) != "1" {
		return fmt.Errorf("invalid binary rebuild skip support")
	}
	return nil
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

// run.lock cannot serialize this: a running child owns it while receiving control requests.
// The bounded wait lets a console-launched parent wait until its request returns; the OS releases a dead owner's lock.
func lockExecutionControl(ctx context.Context, project string) (func() error, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	release, err := codex.LockFile(ctx, filepath.Join(project, ".theora", "data", "execution-control.lock"))
	if err != nil {
		return nil, fmt.Errorf("execution contract control is busy; retry /execution: %w", err)
	}
	return release, nil
}

type executionControlChanged struct{}

func (executionControlChanged) Error() string {
	return lang.Text(lang.Current(), "execution contract 1 requires /execution; stop --now와 /halt는 제거되었습니다. start/stop [goal[/task]] 또는 /run, /stop을 사용하세요")
}

func oldControlCode(err error) int {
	var changed executionControlChanged
	if errors.As(err, &changed) {
		return 2
	}
	return 1
}

// CLI and Telegram may have read contract 0 before activation, so their check and old effects stay under this lock.
func controlRun(ctx context.Context, s *store.Store, project, wake, action, target string) (result controlResult, err error) {
	release, err := lockExecutionControl(ctx, project)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, release()) }()
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return result, err
	}
	if control.Contract == 1 {
		return result, executionControlChanged{}
	}
	return applyRunControl(ctx, s, project, wake, action, target)
}

// The child needs this same lock through backup and activation; the parent identity is published before any child can take it.
func coldParentControl(ctx context.Context, project string, args []string, opts parentOptions) (code int, err error) {
	release, err := lockExecutionControl(ctx, project)
	if err != nil {
		return 1, err
	}
	defer func() {
		if failure := release(); failure != nil {
			code, err = 1, errors.Join(err, failure)
		}
	}()
	path := filepath.Join(project, ".theora", "data", "run.lock")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return 1, err
	}
	lock, err := acquireLock(path)
	if err != nil {
		return 1, fmt.Errorf("lock execution cold start: %w", err)
	}
	defer func() {
		if failure := errors.Join(lock.Close(), os.Remove(path)); failure != nil {
			code, err = 1, errors.Join(err, failure)
		}
	}()
	if _, err := fmt.Fprint(lock, os.Getpid()); err != nil {
		return 1, err
	}
	if err := checkParent(project); err != nil {
		return 1, err
	}
	if err := checkParentUIExecution(ctx, project, opts); err != nil {
		return 1, err
	}
	if code, err := writeParentControl(ctx, project, args, opts); err != nil {
		return code, err
	}
	err = writeParentState(project, parentState{PID: os.Getpid(), Revision: engine.BinaryRevision(), ExecutionContract: executionParentContract})
	return resultCode(err), err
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

// Owned by a newly invoked parent, never by runEngine or next.
func writeExecutionColdStart(ctx context.Context, s *store.Store, a arguments) error {
	generation, err := s.ResetExecution(ctx)
	if err != nil {
		return err
	}
	return selectExecutionColdStart(ctx, s, a, generation)
}

func selectExecutionColdStart(ctx context.Context, s *store.Store, a arguments, generation int64) error {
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
	_, err := s.SelectExecution(ctx, request)
	return err
}
