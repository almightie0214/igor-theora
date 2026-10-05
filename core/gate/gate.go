// Package gate executes argv commands with bounded output and process lifetimes.
package gate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const maxOutput = 1 << 20

// Options applies to the whole command list. Zero values select a 30 minute
// timeout and 1 MiB per output stream. Env overrides only allowed variables.
type Options struct {
	Timeout     time.Duration
	OutputLimit int
	Env         map[string]string
}

type Report struct {
	Commands []CommandResult
	Passed   bool
}

type CommandResult struct {
	Argv                             []string
	ExitCode                         int
	Stdout, Stderr                   []byte
	StdoutTruncated, StderrTruncated bool
	Duration                         time.Duration
}

// Run executes commands in order, stopping at the first error or nonzero exit.
// Partial results are returned with the error; Passed is true only on success.
func Run(ctx context.Context, dir string, commands [][]string, opts Options) (Report, error) {
	var report Report
	opts, err := checkedOptions(opts)
	if err != nil {
		return report, err
	}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	for _, argv := range commands {
		result, err := RunCommand(ctx, dir, argv, opts)
		report.Commands = append(report.Commands, result)
		if err != nil {
			return report, err
		}
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	report.Passed = true
	return report, nil
}

// RunCommand shares the gate's process execution path with the agent run tool.
// A start failure has ExitCode -1; nonzero exits return an *exec.ExitError.
// Cancellation and timeout errors support errors.Is with the context error.
func RunCommand(ctx context.Context, dir string, argv []string, opts Options) (CommandResult, error) {
	started := time.Now()
	result := CommandResult{Argv: append([]string(nil), argv...), ExitCode: -1}
	opts, err := checkedOptions(opts)
	if err != nil {
		return result, err
	}
	if len(argv) == 0 || argv[0] == "" {
		return result, fmt.Errorf("command argv must contain an executable")
	}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, commandEnvironment(opts.Env)
	stdout := cappedOutput{limit: opts.OutputLimit}
	stderr := cappedOutput{limit: opts.OutputLimit}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Bound pipe draining if a descendant keeps inherited output handles open.
	cmd.WaitDelay = time.Second
	closeGroup, err := startProcess(ctx, cmd)
	if err == nil {
		err = cmd.Wait()
		err = errors.Join(err, closeGroup())
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	result.Stdout, result.Stderr = stdout.data, stderr.data
	result.StdoutTruncated, result.StderrTruncated = stdout.truncated, stderr.truncated
	result.Duration = time.Since(started)
	if err != nil {
		return result, fmt.Errorf("execute %q: %w", argv[0], errors.Join(ctx.Err(), err))
	}
	return result, nil
}

func checkedOptions(opts Options) (Options, error) {
	if opts.Timeout < 0 {
		return opts, fmt.Errorf("command timeout must not be negative")
	}
	if opts.OutputLimit < 0 {
		return opts, fmt.Errorf("command output limit must not be negative")
	}
	if opts.Timeout == 0 {
		opts.Timeout = 30 * time.Minute
	}
	if opts.OutputLimit == 0 || opts.OutputLimit > maxOutput {
		opts.OutputLimit = maxOutput
	}
	return opts, nil
}

type cappedOutput struct {
	data      []byte
	limit     int
	truncated bool
}

func (out *cappedOutput) Write(data []byte) (int, error) {
	count := min(len(data), out.limit-len(out.data))
	out.data = append(out.data, data[:count]...)
	out.truncated = out.truncated || count < len(data)
	// Keep draining after reaching the limit so a noisy child never blocks.
	return len(data), nil
}

func commandEnvironment(overrides map[string]string) []string {
	allowed := strings.Fields("PATH HOME USERPROFILE SystemRoot LocalAppData TEMP TMP TMPDIR GOPATH GOCACHE GOMODCACHE GOFLAGS GOTOOLCHAIN GOPROXY HTTPS_PROXY HTTP_PROXY NO_PROXY SSL_CERT_FILE")
	env := make([]string, 0, len(allowed))
	for _, name := range allowed {
		value, ok := overrides[name]
		if !ok {
			value, ok = os.LookupEnv(name)
		}
		if ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}
