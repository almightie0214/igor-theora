package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type parentOptions struct {
	binary         string
	stdin          io.Reader
	stdout, stderr io.Writer
	clock          engine.Clock
	once           func(context.Context, engine.Deps, engine.Trigger) error
	deps           func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error)
	logger         *slog.Logger
	launch         func(string, []string, parentOptions, *childStderr) (int, error)
	support        func(context.Context, string) (executionSupport, error)
	ui             *parentUIOptions
}

type parentState struct {
	ExecutionContract int    `json:"execution_contract"`
	Restarts          int    `json:"restarts"`
	LastExit          int    `json:"last_exit"`
	Revision          string `json:"binary_revision"`
	PID               int    `json:"pid"`
	StoppedAt         string `json:"stopped_at,omitempty"`
	StopReason        string `json:"stop_reason,omitempty"`
}

type parentFailures struct {
	at      []time.Time
	exits   []int
	queries []time.Time
}

func runParent(ctx context.Context, cfg config.Config, args []string, opts parentOptions) (code int, err error) {
	started := opts.clock.Now()
	if err := checkParent(cfg.Project.Path); err != nil {
		return 1, err
	}
	if err := checkExecutionColdStart(cfg.Project.Path); err != nil {
		return 1, err
	}
	defer func() {
		if clearErr := clearParentPID(cfg.Project.Path); clearErr != nil {
			err = errors.Join(err, clearErr)
			code = 1
		}
	}()
	if err := clearOldStop(cfg.Project.Path, started); err != nil {
		return 1, err
	}
	if code, err := coldParentControl(ctx, cfg.Project.Path, args, opts); err != nil {
		return code, err
	}
	if opts.launch == nil {
		opts.launch = launchChild
	}
	startParentUI(ctx, cfg.Project.Path, opts)
	return superviseChildren(ctx, cfg, args, opts)
}

// Only a new parent resets control; child replacement and retries keep it.
func writeParentControl(ctx context.Context, project string, args []string, opts parentOptions) (code int, err error) {
	a, err := parseArguments(args, project)
	if err != nil {
		return 2, err
	}
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return 1, err
	}
	defer func() {
		if closeErr := s.Close(); closeErr != nil {
			code, err = 1, errors.Join(err, closeErr)
		}
	}()
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return 1, err
	}
	if control.Contract > executionParentContract {
		return 1, fmt.Errorf("parent does not support execution contract %d", control.Contract)
	}
	if err := checkExecutionBinary(ctx, opts.binary, executionParentContract, opts); err != nil {
		return 1, err
	}
	if a.until != "" {
		return 2, fmt.Errorf("--until was removed; use start [goal[/task]]")
	}
	if control.Contract == 0 && executionActivationReady {
		generation, failure := activateParentExecution(ctx, project, s)
		if failure != nil {
			return 1, failure
		}
		err = selectExecutionColdStart(ctx, s, a, generation)
	} else {
		err = writeExecutionColdStart(ctx, s, a)
	}
	if err != nil {
		if errors.Is(err, store.ErrControlTargetUnknown) || errors.Is(err, store.ErrControlTargetDone) {
			return 2, err
		}
		return 1, err
	}
	if err := os.Remove(runtimePath(project, "halt")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return 1, err
	}
	return 0, nil
}

func superviseChildren(ctx context.Context, cfg config.Config, args []string, opts parentOptions) (code int, err error) {
	binary, previous := opts.binary, ""
	failed := make(map[string]bool)
	state := parentState{Revision: engine.BinaryRevision(), PID: os.Getpid(), ExecutionContract: executionParentContract}
	reason := "exit"
	defer func() {
		if writeErr := recordParentStop(ctx, cfg.Project.Path, opts.clock, state, reason, err); writeErr != nil {
			code, err = 1, errors.Join(err, writeErr)
		}
	}()
	failures := parentFailures{}
	tail := &childStderr{out: opts.stderr}
	for {
		if err := writeParentState(cfg.Project.Path, state); err != nil {
			return 1, err
		}
		if stopReason, err := parentHalt(ctx, cfg.Project.Path); stopReason != "" {
			reason = stopReason
			return resultCode(err), err
		}
		if err := checkParentChild(ctx, cfg.Project.Path, binary, opts); err != nil {
			return 1, err
		}
		start := opts.clock.Now()
		code, err := opts.launch(binary, args, opts, tail)
		state.LastExit = code
		if writeErr := writeParentState(cfg.Project.Path, state); writeErr != nil {
			return 1, writeErr
		}
		if exit, cause, stopReason := parentExit(ctx, cfg.Project.Path, code, tail.data, err); stopReason != "" {
			reason = stopReason
			return exit, cause
		}
		if replacementFailed(code, previous, opts.clock.Now().Sub(start)) {
			if failure := checkReplacementFailure(ctx, cfg.Project.Path, binary, code, err); failure != nil {
				return 1, failure
			}
			opts.logger.Warn("new child binary failed; returning to previous binary", "binary", binary, "exit", code, "error", err)
			failed[binary] = true
			binary, previous = previous, ""
		} else if code == 2 {
			return 2, err
		} else if code == 3 {
			path, readErr := nextChildBinary(cfg.Project.Path, failed)
			if readErr != nil {
				return 1, readErr
			}
			previous, binary = binary, path
			failures.at, failures.exits = nil, nil
		} else {
			previous = ""
			if err := failures.retry(ctx, cfg, opts, code, string(tail.data)); err != nil && ctx.Err() == nil {
				return 1, err
			}
		}
		state.Restarts++
	}
}

func replacementFailed(code int, previous string, elapsed time.Duration) bool {
	return code != 3 && previous != "" && elapsed <= 10*time.Second
}

func checkReplacementFailure(ctx context.Context, project, binary string, code int, cause error) error {
	contract, err := projectExecutionContract(ctx, project)
	if err != nil {
		return err
	}
	if contract == 1 {
		return fmt.Errorf("new execution child %s failed (exit %d); data retained: %v", binary, code, cause)
	}
	return nil
}

// A busy wake port requires operator action, not a child restart or Maestro.
func parentExit(ctx context.Context, project string, code int, stderr []byte, err error) (int, error, string) {
	if reason, stopErr := parentHalt(ctx, project); reason != "" {
		return resultCode(stopErr), stopErr, reason
	}
	if code == 1 && strings.Contains(string(stderr), " 포트를 쓰는 프로세스를 종료하라") {
		return 1, err, "port"
	}
	if code == 0 {
		return 0, nil, "exit"
	}
	return 0, nil, ""
}

func nextChildBinary(project string, failed map[string]bool) (string, error) {
	data, err := os.ReadFile(filepath.Join(project, ".theora", "runtime", "next"))
	if err != nil {
		return "", err
	}
	path, err := gate.BinaryWithin(filepath.Join(project, ".theora", "runtime"), strings.TrimSpace(string(data)))
	if err != nil {
		return "", err
	}
	for binary := range failed {
		if rel, err := filepath.Rel(binary, path); err == nil && rel == "." {
			return "", errors.New("runtime/next binary already failed after replacement")
		}
	}
	return path, nil
}

func launchChild(binary string, args []string, opts parentOptions, tail *childStderr) (int, error) {
	// No CommandContext, process-group flags or signal forwarding: Ctrl+C reaches
	// both processes in their existing group, and the parent waits for the child.
	cmd := exec.Command(binary, args...)
	cmd.Stdin, cmd.Stdout = opts.stdin, opts.stdout
	pipe, err := cmd.StderrPipe()
	if err != nil {
		return 1, err
	}
	if err := cmd.Start(); err != nil {
		pipe.Close()
		return 1, err
	}
	_, copyErr := io.Copy(tail, pipe)
	err = cmd.Wait()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), errors.Join(err, copyErr)
	}
	if err != nil || copyErr != nil {
		return 1, errors.Join(err, copyErr)
	}
	return 0, nil
}

type childStderr struct {
	out  io.Writer
	data []byte
}

func (w *childStderr) Write(p []byte) (int, error) {
	const size = 64 * 1024
	w.data = append(w.data, p...)
	if len(w.data) > size {
		w.data = append([]byte(nil), w.data[len(w.data)-size:]...)
	}
	return w.out.Write(p)
}

func (f *parentFailures) add(now time.Time, code int) {
	for len(f.at) > 0 && now.Sub(f.at[0]) > 10*time.Minute {
		f.at, f.exits = f.at[1:], f.exits[1:]
	}
	f.at, f.exits = append(f.at, now), append(f.exits, code)
}

func (f *parentFailures) retry(ctx context.Context, cfg config.Config, opts parentOptions, code int, stderr string) error {
	f.add(opts.clock.Now(), code)
	if len(f.at) >= 3 {
		return f.ask(ctx, cfg, opts, stderr)
	}
	return opts.clock.Wait(ctx, 10*time.Second)
}

func (f *parentFailures) ask(ctx context.Context, cfg config.Config, opts parentOptions, stderr string) error {
	now := opts.clock.Now()
	for len(f.queries) > 0 && now.Sub(f.queries[0]) >= time.Hour {
		f.queries = f.queries[1:]
	}
	if len(f.queries) >= 2 {
		return errors.New("parent Maestro hourly query limit reached")
	}
	deps, closeDeps, err := opts.deps(ctx, cfg, opts.logger)
	if err != nil {
		return err
	}
	state, err := readRunState(cfg.Project.Path)
	if err != nil {
		return errors.Join(err, closeDeps())
	}
	// readRunState parsed every RawMessage from valid JSON.
	deps.ObservedState, _ = json.Marshal(state)
	task, err := parentTask(ctx, deps.Store)
	if err == nil {
		f.queries = append(f.queries, opts.clock.Now())
		err = opts.once(ctx, deps, engine.Trigger{Task: task, Stderr: stderr, Exits: append([]int(nil), f.exits...)})
	}
	var decision *engine.ErrMaestroResult
	if closeErr := closeDeps(); closeErr != nil {
		return errors.Join(err, closeErr)
	}
	if !errors.As(err, &decision) {
		return fmt.Errorf("parent Maestro failed: %w", err)
	}
	if decision.Action != "restart" {
		return fmt.Errorf("parent Maestro %s: %s %s: %w", decision.Action, decision.Text, decision.Reason, decision)
	}
	f.at, f.exits = nil, nil
	return nil
}

func parentTask(ctx context.Context, s *store.Store) (graph.TaskRef, error) {
	goals, err := s.Goals(ctx)
	if err != nil {
		return graph.TaskRef{}, err
	}
	var latest, open store.Run
	for _, goal := range goals {
		tasks, err := s.Tasks(ctx, goal.ID)
		if err != nil {
			return graph.TaskRef{}, err
		}
		for _, task := range tasks {
			runs, err := s.Runs(ctx, graph.TaskRef{GoalID: goal.ID, ID: task.ID}, nil)
			if err != nil {
				return graph.TaskRef{}, err
			}
			for _, run := range runs {
				if run.ID > latest.ID {
					latest = run
				}
				if run.Status == "running" && run.ID > open.ID {
					open = run
				}
			}
		}
	}
	if open.ID != 0 {
		latest = open
	}
	if latest.ID == 0 {
		return graph.TaskRef{}, errors.New("no Task run for parent Maestro query")
	}
	return graph.TaskRef{GoalID: latest.GoalID, ID: latest.TaskID}, nil
}

func runCommand(ctx context.Context, cfg config.Config, a arguments, out, stderr io.Writer, logger *slog.Logger) (int, error) {
	if a.child {
		if err := checkChildExecution(ctx, cfg.Project.Path); err != nil {
			return 1, err
		}
		return runChild(ctx, cfg.Project.Path, runEngine(ctx, cfg, logger, runDeps, a.wakeAt))
	}
	binary, err := os.Executable()
	if err != nil {
		return 1, err
	}
	return runParent(ctx, cfg, a.childArgs, parentOptions{binary: binary, stdin: os.Stdin, stdout: out, stderr: stderr, clock: clock{}, once: engine.MaestroOnce, deps: runDeps, logger: logger})
}

func runChild(ctx context.Context, project string, err error) (int, error) {
	var restart *engine.ErrRestartInto
	if errors.As(err, &restart) {
		path := filepath.Join(project, ".theora", "runtime", "next")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return 1, err
		}
		if err := os.WriteFile(path, []byte(restart.Binary), 0600); err != nil {
			return 1, err
		}
		return 3, nil
	}
	if runConfigurationError(err) {
		return 2, err
	}
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return 0, nil
	}
	return resultCode(err), err
}
