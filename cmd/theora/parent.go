package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/lang"
)

type parentOptions struct {
	binary         string
	stdin          io.Reader
	stdout, stderr io.Writer
	clock          engine.Clock
	cold           bool
	logger         *slog.Logger
	launch         func(string, []string, parentOptions, *childStderr) (int, error)
	ui             *parentUIOptions
}

type parentState struct {
	Restarts   int    `json:"restarts"`
	LastExit   int    `json:"last_exit"`
	Revision   string `json:"binary_revision"`
	PID        int    `json:"pid"`
	StoppedAt  string `json:"stopped_at,omitempty"`
	StopReason string `json:"stop_reason,omitempty"`
	ColdStart  int    `json:"cold_start,omitempty"`
}

func runParent(ctx context.Context, cfg config.Config, args []string, opts parentOptions) (code int, err error) {
	started := opts.clock.Now()
	release, err := lockEngineFile("parent")
	if err != nil {
		return 2, err
	}
	defer func() { err = errors.Join(err, release()) }()
	defer func() {
		if clearErr := clearParentPID(cfg.Project.Path); clearErr != nil {
			err = errors.Join(err, clearErr)
			code = 1
		}
	}()
	if err := clearOldStop(cfg.Project.Path, started); err != nil {
		return 1, err
	}
	if opts.launch == nil {
		opts.launch = launchChild
	}
	opts.cold = true
	startParentUI(ctx, cfg.Project.Path, opts)
	return superviseChildren(ctx, cfg, args, opts)
}

func superviseChildren(ctx context.Context, cfg config.Config, args []string, opts parentOptions) (code int, err error) {
	binary := opts.binary
	state := parentIdentity(opts.cold)
	reason := "exit"
	defer func() {
		if writeErr := recordParentStop(ctx, cfg.Project.Path, opts.clock, state, reason); writeErr != nil {
			code, err = 1, errors.Join(err, writeErr)
		}
	}()
	tail := &childStderr{out: opts.stderr}
	for {
		if err := writeParentState(state); err != nil {
			return 1, err
		}
		if stopReason, err := parentHalt(ctx, cfg.Project.Path); stopReason != "" {
			reason = stopReason
			return resultCode(err), err
		}
		start := opts.clock.Now()
		tail.data = nil
		launchArgs, readErr := parentChildArgs(cfg.Project.Path, args, state.ColdStart)
		if readErr != nil {
			return 1, readErr
		}
		code, err := opts.launch(binary, launchArgs, opts, tail)
		state.LastExit = code
		if writeErr := writeParentState(state); writeErr != nil {
			return 1, writeErr
		}
		if exit, cause, stopReason := parentExit(ctx, cfg.Project.Path, code, tail.data, err); stopReason != "" {
			reason = stopReason
			logChildExit(opts.logger, code, opts.clock.Now().Sub(start), "stop", stopReason)
			return exit, cause
		}
		if nextCode, nextErr := parentNext(ctx, opts, code, opts.clock.Now().Sub(start)); nextCode != 0 {
			return nextCode, errors.Join(err, nextErr)
		}

		state.Restarts++
	}
}

// A busy wake port requires operator action, not a child restart.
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

func launchChild(binary string, args []string, opts parentOptions, tail *childStderr) (int, error) {
	// No CommandContext, process group, or signal forwarding: Ctrl+C already reaches both, and the parent waits.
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
	err = errors.Join(cmd.Wait(), copyErr)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), err
	}
	if err != nil {
		return 1, err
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

func runCommand(ctx context.Context, a arguments, out, stderr io.Writer, logger *slog.Logger) (int, error) {
	binary, err := binaryEntry()
	if err != nil {
		return 1, err
	}
	return runParent(ctx, config.Config{Project: config.Project{Path: a.project}}, a.childArgs, parentOptions{binary: binary, stdin: os.Stdin, stdout: out, stderr: stderr, clock: clock{}, logger: logger})
}

func runChild(ctx context.Context, project string, err error) (int, error) {
	var required parentRestartRequired
	if errors.As(err, &required) {
		return 0, nil
	}
	var settings runSettingsError
	if runConfigurationError(err) || errors.Is(err, errEngineRunning) || errors.As(err, &settings) {
		return 2, err
	}
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return 0, nil
	}
	return resultCode(err), err
}

func parentNext(ctx context.Context, opts parentOptions, code int, elapsed time.Duration) (int, error) {
	if code == 2 {
		logChildExit(opts.logger, code, elapsed, "config", "")
		return 2, nil
	}
	logChildExit(opts.logger, code, elapsed, "retry", "")
	if err := opts.clock.Wait(ctx, 10*time.Second); err != nil && ctx.Err() == nil {
		return 1, err
	}
	return 0, nil
}
