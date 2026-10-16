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

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

// All preparation paths are integrated. Only a newly invoked supported parent
// may activate; a child under an old parent keeps contract 0.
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

// Serialize cold activation with old control writes, signals and process launch.
// run.lock cannot serve this purpose: a running child owns it while receiving
// control requests. The bounded wait also lets a console-launched parent wait
// until its launching request has returned. Dead owners use acquireLock's PID check.
func lockExecutionControl(ctx context.Context, project string) (*os.File, error) {
	path := filepath.Join(project, ".theora", "data", "execution-control.lock")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	first := true
	for {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("lock execution control: %w", err)
		}
		var lock *os.File
		var err error
		if first {
			lock, err = acquireLock(path)
			first = false
		} else {
			// Poll without PID reads: an open reader can block the owner's
			// removal. An owner that dies during this wait is checked next call.
			lock, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		}
		if err == nil {
			if _, err := fmt.Fprint(lock, os.Getpid()); err != nil {
				return nil, errors.Join(err, closeExecutionControl(lock))
			}
			return lock, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if err := (clock{}).Wait(ctx, 10*time.Millisecond); err != nil {
			return nil, fmt.Errorf("execution contract control is busy; retry /execution: %w", err)
		}
	}
}

// A waiter briefly opens the PID file while checking its owner. On Windows
// that read can delay deletion even after the owner closes its own handle.
// Keep ownership until removal succeeds; permanent failures remain errors.
func closeExecutionControl(lock *os.File) error {
	closeErr := lock.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		err := os.Remove(lock.Name())
		if err == nil {
			return closeErr
		}
		if waitErr := (clock{}).Wait(ctx, 10*time.Millisecond); waitErr != nil {
			return errors.Join(closeErr, err, waitErr)
		}
	}
}

type executionControlChanged struct{}

func (executionControlChanged) Error() string {
	return "execution contract 1 requires /execution; stop --now와 /halt는 제거되었습니다. start/stop [goal[/task]] 또는 /run, /stop을 사용하세요"
}

func oldControlCode(err error) int {
	var changed executionControlChanged
	if errors.As(err, &changed) {
		return 2
	}
	return 1
}

// CLI and Telegram may have read contract 0 before a cold parent activated.
// Keep their final check and all old control effects under the parent's lock.
func controlRun(ctx context.Context, s *store.Store, project, wake, action, target string) (result controlResult, err error) {
	lock, err := lockExecutionControl(ctx, project)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, closeExecutionControl(lock)) }()
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return result, err
	}
	if control.Contract == 1 {
		return result, executionControlChanged{}
	}
	return applyRunControl(ctx, s, project, wake, action, target)
}

// Hold the same exclusive lock a child needs through backup and activation,
// then publish the parent identity before allowing any child to take it.
func coldParentControl(ctx context.Context, project string, args []string, opts parentOptions) (code int, err error) {
	controlLock, err := lockExecutionControl(ctx, project)
	if err != nil {
		return 1, err
	}
	defer func() {
		if failure := closeExecutionControl(controlLock); failure != nil {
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

// This path is owned by a newly invoked parent, never by runEngine or next.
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
