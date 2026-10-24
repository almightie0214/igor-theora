package main

import (
	"context"
	"errors"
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
	"github.com/almightie0214/igor-theora/core/lang"
)

type parentOptions struct {
	binary         string
	stdin          io.Reader
	stdout, stderr io.Writer
	clock          engine.Clock
	cold           bool
	steady         func() error
	logger         *slog.Logger
	launch         func(string, []string, parentOptions, *childStderr) (int, error)
	skipSupport    func(context.Context, string) error
	childEnv       []string
	ui             *parentUIOptions
}

type parentState struct {
	ExecutionContract int                   `json:"execution_contract"`
	Restarts          int                   `json:"restarts"`
	LastExit          int                   `json:"last_exit"`
	Revision          string                `json:"binary_revision"`
	PID               int                   `json:"pid"`
	StoppedAt         string                `json:"stopped_at,omitempty"`
	StopReason        string                `json:"stop_reason,omitempty"`
	Protocol          int                   `json:"protocol"`
	ColdStart         int                   `json:"cold_start,omitempty"`
	ReplaceFailed     *parentReplaceFailed  `json:"replace_failed,omitempty"`
	RestartFailing    *parentRestartFailing `json:"restart_failing,omitempty"`
	RestartSteady     string                `json:"restart_steady,omitempty"`
}

type parentReplaceFailed struct {
	Revision string `json:"revision"`
	Binary   string `json:"binary"`
	Exit     int    `json:"exit"`
	Stderr   string `json:"stderr"`
	At       string `json:"at"`
}

type parentRestartFailing struct {
	At     string `json:"at"`
	Count  int    `json:"count"`
	Exit   int    `json:"exit"`
	Stderr string `json:"stderr"`
}

type parentFailures struct{ at []time.Time }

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
	if code, err := publishParent(ctx, cfg.Project.Path); err != nil {
		return code, err
	}
	if opts.launch == nil {
		opts.launch = launchChild
	}
	opts.cold = true
	startParentUI(ctx, cfg.Project.Path, opts)
	return superviseChildren(ctx, cfg, args, opts)
}

func superviseChildren(ctx context.Context, cfg config.Config, args []string, opts parentOptions) (code int, err error) {
	binary, previous := opts.binary, ""
	replacement := parentReplacement{}
	state := parentIdentity(opts.cold)
	reason := "exit"
	defer func() {
		if writeErr := recordParentStop(ctx, cfg.Project.Path, opts.clock, state, reason); writeErr != nil {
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
		start := opts.clock.Now()
		tail.data = nil
		launchOpts := opts
		skip := ""
		if binary == replacement.skipBinary {
			skip = replacement.skipHead
		}
		launchOpts.childEnv = childEnvironment(skip)
		launchOpts.steady = func() error {
			if state.RestartFailing != nil {
				state.RestartFailing = nil
				state.RestartSteady = opts.clock.Now().UTC().Format(time.RFC3339Nano)
				failures.at = nil
			}
			if previous != "" {
				state.ReplaceFailed = nil
			}
			return writeParentState(cfg.Project.Path, state)
		}
		launchArgs, readErr := parentChildArgs(cfg.Project.Path, args, state.ColdStart)
		if readErr != nil {
			return 1, readErr
		}
		code, err := opts.launch(binary, launchArgs, launchOpts, tail)
		state.LastExit = code
		if writeErr := writeParentState(cfg.Project.Path, state); writeErr != nil {
			return 1, writeErr
		}
		if exit, cause, stopReason := parentExit(ctx, cfg.Project.Path, code, tail.data, err); stopReason != "" {
			reason = stopReason
			return exit, cause
		}
		if replacementFailed(code, previous, opts.clock.Now().Sub(start)) {
			state.ReplaceFailed = &parentReplaceFailed{Revision: replacement.head, Binary: binary, Exit: code, Stderr: stderrEnd(tail.data), At: opts.clock.Now().UTC().Format(time.RFC3339Nano)}
			opts.logger.Warn("new child binary failed; returning to previous binary", "binary", binary, "exit", code, "error", err)
			replacement.skipBinary, replacement.skipHead = previous, replacement.head
			binary, previous = previous, ""
		} else if code == 2 {
			return 2, err
		} else if code == 3 {
			path, readErr := nextChildBinary(cfg.Project.Path)
			if readErr != nil {
				return 1, readErr
			}
			previous, binary = replacement.accept(ctx, binary, path, opts)
			failures.at = nil
		} else {
			previous = ""
			failures.record(&state, opts.clock.Now(), code, tail.data)
			if err := writeParentState(cfg.Project.Path, state); err != nil {
				return 1, err
			}
			if err := opts.clock.Wait(ctx, 10*time.Second); err != nil && ctx.Err() == nil {
				return 1, err
			}
		}
		state.Restarts++
	}
}

func replacementFailed(code int, previous string, elapsed time.Duration) bool {
	return code != 3 && previous != "" && elapsed <= 10*time.Second
}

type parentReplacement struct {
	head, skipBinary, skipHead string
}

func (r *parentReplacement) accept(ctx context.Context, current, next string, opts parentOptions) (string, string) {
	head, err := checkReplacement(ctx, next, opts)
	if err != nil {
		opts.logger.Warn("replacement not accepted; returning to requesting binary", "binary", next, "error", err)
		r.skipBinary, r.skipHead = current, head
		return "", current
	}
	r.head = head
	r.skipBinary, r.skipHead = "", ""
	return current, next
}

// A busy wake port requires operator action, not a child restart or Maestro.
func parentExit(ctx context.Context, project string, code int, stderr []byte, err error) (int, error, string) {
	if reason, stopErr := parentHalt(ctx, project); reason != "" {
		return resultCode(stopErr), stopErr, reason
	}
	if code == 1 {
		for _, format := range lang.All("%s 포트를 쓰는 프로세스를 종료하라: %w") {
			prefix, suffix, _ := strings.Cut(format, "%s")
			suffix, _, _ = strings.Cut(suffix, "%w")
			if strings.Contains(string(stderr), prefix) && strings.Contains(string(stderr), suffix) {
				return 1, err, "port"
			}
		}
	}
	if code == 0 {
		return 0, nil, "exit"
	}
	return 0, nil, ""
}

func nextChildBinary(project string) (string, error) {
	data, err := os.ReadFile(filepath.Join(project, ".theora", "runtime", "next"))
	if err != nil {
		return "", err
	}
	path, err := gate.BinaryWithin(filepath.Join(project, ".theora", "runtime"), strings.TrimSpace(string(data)))
	if err != nil {
		return "", err
	}
	return path, nil
}

func launchChild(binary string, args []string, opts parentOptions, tail *childStderr) (int, error) {
	// No CommandContext, process group, or signal forwarding: Ctrl+C already reaches both, and the parent waits.
	cmd := exec.Command(binary, args...)
	cmd.Env = opts.childEnv
	cmd.Stdin, cmd.Stdout = opts.stdin, opts.stdout
	pipe, err := cmd.StderrPipe()
	if err != nil {
		return 1, err
	}
	if err := cmd.Start(); err != nil {
		pipe.Close()
		return 1, err
	}
	done := make(chan error, 1)
	go func() {
		_, copyErr := io.Copy(tail, pipe)
		done <- errors.Join(cmd.Wait(), copyErr)
	}()
	steady, cancel := opts.clock.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	select {
	case err = <-done:
	case <-steady.Done():
		if opts.steady != nil {
			err = opts.steady()
		}
		err = errors.Join(err, <-done)
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), err
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}

func childEnvironment(skip string) []string {
	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(key, "THEORA_REBUILD_SKIP") {
			env = append(env, entry)
		}
	}
	if skip != "" {
		env = append(env, "THEORA_REBUILD_SKIP="+skip)
	}
	return env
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

func runCommand(ctx context.Context, cfg config.Config, a arguments, out, stderr io.Writer, logger *slog.Logger) (int, error) {
	binary, err := os.Executable()
	if err != nil {
		return 1, err
	}
	return runParent(ctx, cfg, a.childArgs, parentOptions{binary: binary, stdin: os.Stdin, stdout: out, stderr: stderr, clock: clock{}, logger: logger})
}

func runChild(ctx context.Context, project string, err error) (int, error) {
	var required parentRestartRequired
	if errors.As(err, &required) {
		return 0, nil
	}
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
