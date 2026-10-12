// Package gate executes argv commands with bounded output and process lifetimes.
package gate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

const maxOutput = 1 << 20

// Options applies to the whole command list. Zero values select a 30 minute
// timeout and 1 MiB per output stream. Env overrides only allowed variables.
// Affected selects packages from ChangedFiles when a command uses {affected};
// All replaces selection with ./... . Stdin is input for RunCommand.
type Options struct {
	Timeout      time.Duration
	OutputLimit  int
	Env          map[string]string
	Affected     []string
	ChangedFiles []string
	Packages     []string // Always added after affected selection; ignored by All.
	All          bool
	Stdin        string
}

type Report struct {
	Commands []CommandResult
	Passed   bool
	Affected []string
}

type CommandResult struct {
	Argv                             []string
	ExitCode                         int
	Stdout, Stderr                   []byte
	StdoutTruncated, StderrTruncated bool
	Duration                         time.Duration
	Skipped                          string `json:"skipped,omitempty"`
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
	if err := selectAffected(ctx, dir, commands, opts, &report); err != nil {
		return report, err
	}
	for _, argv := range commands {
		expanded, uses := expandAffected(argv, report.Affected)
		if uses && len(report.Affected) == 0 {
			report.Commands = append(report.Commands, CommandResult{Argv: append([]string(nil), argv...), Skipped: "no affected packages"})
			continue
		}
		result, err := RunCommand(ctx, dir, expanded, opts)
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

func selectAffected(ctx context.Context, dir string, commands [][]string, opts Options, report *Report) error {
	uses := false
	for _, argv := range commands {
		_, found := expandAffected(argv, nil)
		uses = uses || found
	}
	if !uses {
		return nil
	}
	if len(opts.Affected) == 0 {
		return fmt.Errorf("gate.json: {affected} without affected")
	}
	report.Affected = []string{}
	if opts.All {
		report.Affected = []string{"./..."}
		return nil
	}
	input := opts
	input.Stdin = strings.Join(opts.ChangedFiles, "\n")
	if len(opts.ChangedFiles) > 0 {
		input.Stdin += "\n"
	}
	result, err := RunCommand(ctx, dir, opts.Affected, input)
	report.Commands = append(report.Commands, result)
	if err != nil {
		return err
	}
	if result.StdoutTruncated {
		return fmt.Errorf("affected command output truncated")
	}
	for _, line := range strings.Split(string(result.Stdout), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line != "" {
			report.Affected = append(report.Affected, line)
		}
	}
	if len(opts.Packages) > 0 {
		seen := make(map[string]bool)
		for _, pkg := range append(report.Affected, opts.Packages...) {
			seen[pkg] = true
		}
		report.Affected = report.Affected[:0]
		for pkg := range seen {
			report.Affected = append(report.Affected, pkg)
		}
		sort.Strings(report.Affected)
	}
	return nil
}

func expandAffected(argv, packages []string) ([]string, bool) {
	var expanded []string
	uses := false
	for _, arg := range argv {
		if arg == "{affected}" {
			expanded = append(expanded, packages...)
			uses = true
		} else {
			expanded = append(expanded, arg)
		}
	}
	return expanded, uses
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
	if opts.Stdin != "" {
		cmd.Stdin = strings.NewReader(opts.Stdin)
	}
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
