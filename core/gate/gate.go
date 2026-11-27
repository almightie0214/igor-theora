package gate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

const maxOutput = 1 << 20

// LookPath uses the same executable search as gate command execution.
func LookPath(file string) error {
	_, err := exec.LookPath(file)
	return err
}

// Zero values select 1 MiB per output stream. Timeout bounds one command only for a caller that chooses a limit;
// a gate run has no time limit and ends by cancellation. Env overrides only allowed variables.
// All replaces {changed-file} inputs with every tracked file and ignores path filters.
type Options struct {
	Timeout     time.Duration
	IdleTimeout time.Duration
	Clock       interface {
		Now() time.Time
		WithTimeout(context.Context, time.Duration) (context.Context, context.CancelFunc)
	}
	TaskEnv         bool
	OutputLimit     int
	Env             map[string]string
	Changes         []FileChange // Default M/D entries when CommandOptions[i].Input is nil.
	All             bool
	TempDir         string // Directory for {changed-file} input files; empty uses os.MkdirTemp.
	LowIntegrity    bool   // Windows Low token; other platforms reject execution.
	Stdin           string
	Observe         func(Progress)
	CommandOptions  []CommandOptions // Indexed by commands.
	Tests           []TestOption
	Prepare         []PrepareOption
	PrepareCacheDir string          // Default: <dir>/.theora/prepare.
	Prepared        bool            // Caller already ran Prepare; deliver PreparedResults without re-running.
	PreparedResults []CommandResult // Pre-executed prepare results delivered when Prepared is true.
}

type CommandOptions struct {
	Dir           string // Empty selects the Run directory.
	Label         string
	ExpectFailure bool
	TaskEnv       bool
	LiteralArgs   bool          // Auxiliary checks use argv literally, not gate placeholders.
	AfterTests    bool          // Run after the structured Tests stage instead of before it.
	Paths         []string      // Optional path filter patterns (prefix dir/, ** glob, ! negation).
	Input         *CommandInput // Optional per-command input; nil falls back to Options-level input.
	JUnit         *JUnitOptions // Optional JUnit XML report location and root directory.
}

// Result is set exactly once, right after the command is appended.
type Progress struct {
	Step, Steps int
	Argv        []string
	Result      *CommandResult
}

func emitProgress(observe func(Progress), step, steps int, argv []string, result *CommandResult) {
	if observe != nil {
		observe(Progress{Step: step, Steps: steps, Argv: argv, Result: result})
	}
}

type Report struct {
	Commands []CommandResult
	Passed   bool
}

type CommandResult struct {
	Argv                             []string
	DefinitionArgv                   []string     `json:"-"` // Unexpanded definition argv when executed via Run.
	DefinitionIndex                  int          `json:"-"` // 0-based index in definition commands; -1 for stage runs.
	JUnit                            *JUnitResult `json:"-"` // Raw JUnit XML collected from the command's report file.
	TestReport                       *TestReport  `json:"-"` // Structured runner report for Stage == "test" commands.
	ExitCode                         int
	Stdout, Stderr                   []byte
	StdoutTruncated, StderrTruncated bool
	Duration                         time.Duration
	Skipped                          string `json:"skipped,omitempty"`
	Stage                            string `json:"stage,omitempty"`
	Label                            string `json:"label,omitempty"`
	ExpectFailure                    bool   `json:"expect_failure,omitempty"`
	// Tail is the last tailOutput bytes of both streams and Units the units that started and never ended; a
	// command that ended normally keeps neither.
	Tail            []byte   `json:"tail,omitempty"`
	Units           []string `json:"units,omitempty"`
	stopped         bool
	regression      regressionOutcome
	executionFailed bool // runCommand returned an error, independently of the process exit code.
}

type regressionOutcome uint8

const (
	regressionFailureAccepted regressionOutcome = iota + 1
	regressionBasePassed
)

// EvaluateCommand records the execution outcome before resource cleanup. exited
// means a completed process (including signal termination), not a start or wait
// error. Callers must preserve any later cleanup error in their final result.
func EvaluateCommand(result *CommandResult, exited bool, cancelErr, err error) (failure error) {
	defer func() { result.executionFailed = failure != nil }()
	result.regression = 0
	if cancelErr != nil {
		return errors.Join(cancelErr, err)
	}
	if !exited {
		return err
	}
	if result.ExpectFailure {
		if result.ExitCode != 0 {
			result.regression = regressionFailureAccepted
			return nil
		}
		if err == nil {
			result.regression = regressionBasePassed
			return fmt.Errorf("regression check passes without fix")
		}
	}
	if err == nil && result.ExitCode != 0 {
		return fmt.Errorf("command exited with code %d", result.ExitCode)
	}
	return err
}

func Run(ctx context.Context, dir string, commands [][]string, opts Options) (report Report, runErr error) {
	opts, err := checkedOptions(opts)
	if err != nil {
		return report, err
	}
	prepSteps := len(opts.Prepare)
	if opts.Prepared {
		prepSteps = len(opts.PreparedResults)
	}
	steps := prepSteps + len(commands) + len(opts.Tests)
	prepareCleanup, err := runPreparePhase(ctx, dir, steps, opts, &report)
	defer func() {
		if cleanupErr := prepareCleanup(); cleanupErr != nil {
			runErr = errors.Join(runErr, cleanupErr)
			report.Passed = false
		}
	}()
	if err != nil {
		return report, err
	}
	sel := prepareSelection(commands, opts)
	writer := changedFileWriter{baseDir: opts.TempDir}
	units := unitFileSet{dir: opts.TempDir}
	defer func() {
		if cleanupErr := errors.Join(writer.cleanup(), units.cleanup()); cleanupErr != nil {
			runErr = errors.Join(runErr, cleanupErr)
			report.Passed = false
		}
	}()
	if err := runCommandsPhase(ctx, dir, commands, opts, sel, steps, false, &writer, &units, &report); err != nil {
		return report, err
	}
	if err := runTestsPhase(ctx, dir, opts, steps, &units, &report); err != nil {
		return report, err
	}
	if err := runCommandsPhase(ctx, dir, commands, opts, sel, steps, true, &writer, &units, &report); err != nil {
		return report, err
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	report.Passed = true
	return report, nil
}

func runCommandsPhase(ctx context.Context, dir string, commands [][]string, opts Options, sel runSelection, steps int, afterTests bool, writer *changedFileWriter, units *unitFileSet, report *Report) error {
	for i, argv := range commands {
		command := commandOption(opts, i)
		if command.AfterTests != afterTests {
			continue
		}
		if err := runOneGateCommand(ctx, dir, i, argv, command, opts, sel, steps, writer, units, report); err != nil {
			return err
		}
	}
	return nil
}

func runOneGateCommand(ctx context.Context, dir string, i int, argv []string, command CommandOptions, opts Options, sel runSelection, steps int, writer *changedFileWriter, units *unitFileSet, report *Report) error {
	step := len(report.Commands) + 1
	emitProgress(opts.Observe, step, steps, argv, nil)
	if reason := skipCommandReason(sel, i); reason != "" {
		report.Commands = append(report.Commands, CommandResult{
			Argv: append([]string(nil), argv...), DefinitionArgv: append([]string(nil), argv...),
			DefinitionIndex: i, Skipped: reason, Label: command.Label, ExpectFailure: command.ExpectFailure,
		})
		emitProgress(opts.Observe, step, steps, argv, &report.Commands[len(report.Commands)-1])
		return nil
	}
	changedPath := ""
	if sel.usesChangedFile[i] {
		var err error
		changedPath, err = writer.write(sel.changes[i], sel.units[i])
		if err != nil {
			return err
		}
	}
	expanded := expandCommandArgs(argv, changedPath, command.LiteralArgs)
	commandDir := dir
	if command.Dir != "" {
		commandDir = command.Dir
	}
	if err := PrepareJUnit(commandDir, command.JUnit); err != nil {
		return err
	}
	result, err := runCommand(ctx, commandDir, expanded, opts, command, units.path(step))
	result.DefinitionIndex = i
	if !slices.Equal(expanded, argv) {
		result.DefinitionArgv = append([]string(nil), argv...)
	}
	if rmErr := CollectJUnit(commandDir, command.JUnit, &result); rmErr != nil {
		err = errors.Join(err, rmErr)
	}
	report.Commands = append(report.Commands, result)
	emitProgress(opts.Observe, step, steps, argv, &report.Commands[len(report.Commands)-1])
	return err
}

func skipCommandReason(sel runSelection, i int) string {
	if sel.pathSkipped[i] {
		return "no matching changes"
	}
	return ""
}

// Cancellation and timeout errors support errors.Is with the context error.
func RunCommand(ctx context.Context, dir string, argv []string, opts Options) (CommandResult, error) {
	return runCommand(ctx, dir, argv, opts, CommandOptions{}, "")
}

func runCommand(ctx context.Context, dir string, argv []string, opts Options, command CommandOptions, unitFile string) (CommandResult, error) {
	return runCommandExec(ctx, dir, argv, opts, command, unitFile, nil, nil)
}

func prepareCommandEnv(opts Options, command CommandOptions, unitFile string, extraEnv []string) ([]string, func() error, error) {
	env := Environment(opts.Env)
	cleanup := noopCleanup
	if opts.TaskEnv || command.TaskEnv {
		var err error
		env, cleanup, err = taskEnvironment(opts.Env)
		if err != nil {
			return nil, noopCleanup, err
		}
	}
	// Per-command paths and runner env vars are appended directly rather than exposed through Environment.
	if unitFile != "" {
		env = append(env, "THEORA_UNIT_FILE="+unitFile)
	}
	if len(extraEnv) > 0 {
		env = append(env, extraEnv...)
	}
	return env, cleanup, nil
}

func runCommandExec(ctx context.Context, dir string, argv []string, opts Options, command CommandOptions, unitFile string, extraEnv []string, stdoutSink func(*idleWatch, *cappedOutput) io.Writer) (result CommandResult, resultErr error) {
	started := time.Now()
	result = CommandResult{Argv: append([]string(nil), argv...), DefinitionIndex: -1, ExitCode: -1, Label: command.Label, ExpectFailure: command.ExpectFailure}
	// Record the final error after cleanup has had a chance to add to it.
	defer func() { result.executionFailed = resultErr != nil }()
	opts, err := checkedOptions(opts)
	if err != nil {
		return result, err
	}
	if len(argv) == 0 || argv[0] == "" {
		return result, fmt.Errorf("command argv must contain an executable")
	}
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	env, cleanupEnv, err := prepareCommandEnv(opts, command, unitFile, extraEnv)
	if err != nil {
		return result, err
	}
	defer func() {
		if err := cleanupEnv(); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("remove gh configuration directory: %w", err))
		}
	}()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, env
	if opts.Stdin != "" {
		cmd.Stdin = strings.NewReader(opts.Stdin)
	}
	watch := startIdle(ctx, opts.IdleTimeout, opts.Clock, cancel)
	defer watch.close()
	tail := &tailBuffer{}
	stdout := cappedOutput{limit: opts.OutputLimit, idle: watch, tail: tail}
	stderr := cappedOutput{limit: opts.OutputLimit, idle: watch, tail: tail}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if stdoutSink != nil {
		cmd.Stdout = stdoutSink(watch, &stdout)
	}
	// Bound pipe draining if a descendant keeps inherited output handles open.
	cmd.WaitDelay = time.Second
	group, err := startProcess(ctx, cmd, opts.LowIntegrity, false, false)
	if err == nil {
		err = cmd.Wait()
		watch.close()
		result.ExitCode = cmd.ProcessState.ExitCode()
		var exit *exec.ExitError
		exited := err == nil || errors.As(err, &exit)
		err = EvaluateCommand(&result, exited, context.Cause(ctx), err)
		err = errors.Join(err, group.close())
	}
	result.Stdout, result.Stderr = stdout.data, stderr.data
	result.StdoutTruncated, result.StderrTruncated = stdout.truncated, stderr.truncated
	result.Duration = time.Since(started)
	// A command ended by cancellation keeps where it stopped; one that finished keeps neither.
	if context.Cause(ctx) != nil {
		result.stopped = true
		result.Tail, result.Units = tail.bytes(), unfinishedUnits(unitFile)
	}
	if err != nil {
		return result, fmt.Errorf("execute %q: %w", argv[0], errors.Join(context.Cause(ctx), err))
	}
	return result, nil
}

// release runs after the launcher is collected: Cancel can fire for as long as Wait runs.
type processGroup struct {
	terminate func() error
	release   func() error
}

func (g processGroup) close() error { return errors.Join(g.terminate(), g.release()) }

// Background owns a process tree until Stop, even if its launcher exits first.
type Background struct {
	done     chan struct{}
	group    processGroup
	mu       sync.Mutex
	stopped  bool
	exitCode int
}

// Start launches a hidden process with the same environment allowlist as gate commands.
// The caller must Stop on every return path to release the tree and its handles.
func Start(ctx context.Context, dir string, argv []string, env map[string]string, out io.Writer) (*Background, error) {
	if len(argv) == 0 || argv[0] == "" {
		return nil, fmt.Errorf("command argv must contain an executable")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, Environment(env)
	cmd.Stdout, cmd.Stderr = out, out
	return startBackground(ctx, cmd)
}

// StartPipe leaves stdin and stdout open to the caller and uses the supplied environment as-is.
// The caller owns both pipes and must Stop the background tree on every return path.
func StartPipe(ctx context.Context, dir string, argv []string, env []string, stderr io.Writer) (*Background, io.WriteCloser, io.ReadCloser, error) {
	if len(argv) == 0 || argv[0] == "" {
		return nil, nil, nil, fmt.Errorf("command argv must contain an executable")
	}
	// Explicit pipes survive launcher collection while descendants still use them.
	input, stdin, err := os.Pipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("open stdin pipe: %w", err)
	}
	stdout, output, err := os.Pipe()
	if err != nil {
		return nil, nil, nil, errors.Join(fmt.Errorf("open stdout pipe: %w", err), input.Close(), stdin.Close())
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, append([]string{}, env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = input, output, stderr
	b, err := startBackground(ctx, cmd)
	err = errors.Join(err, input.Close(), output.Close())
	if err != nil {
		if b != nil {
			err = errors.Join(err, b.Stop())
		}
		return nil, nil, nil, errors.Join(err, stdin.Close(), stdout.Close())
	}
	return b, stdin, stdout, nil
}

func startBackground(ctx context.Context, cmd *exec.Cmd) (*Background, error) {
	cmd.WaitDelay = time.Second
	group, err := startProcess(ctx, cmd, false, false, true)
	if err != nil {
		return nil, fmt.Errorf("execute %q: %w", cmd.Args[0], err)
	}
	b := &Background{done: make(chan struct{}), group: group, exitCode: -1}
	go func() {
		err := cmd.Wait()
		var exit *exec.ExitError
		if err == nil || errors.As(err, &exit) {
			b.exitCode = cmd.ProcessState.ExitCode()
		}
		close(b.done)
	}()
	return b, nil
}

// Done closes after launcher collection and executor-owned output draining; StartPipe stdout is caller-owned.
func (b *Background) Done() <-chan struct{} { return b.done }

// ExitCode is valid after Done closes; execution failure or signal termination is -1.
func (b *Background) ExitCode() int { return b.exitCode }

// Stop terminates the tree, joins its launcher, then releases the group handle.
// Only termination and release errors are returned; later calls do nothing.
func (b *Background) Stop() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped {
		return nil
	}
	b.stopped = true
	err := b.group.terminate()
	<-b.done
	return errors.Join(err, b.group.release())
}

// A browser hands its window to another process and its launcher exits at once, so the caller cannot learn the lifetime from the process; a Windows job also ends with its owner.
// Every return path must call stop; a later call does nothing.
func StartDesktop(ctx context.Context, path string, args []string) (func() error, error) {
	if path == "" {
		return nil, fmt.Errorf("command argv must contain an executable")
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.WaitDelay = time.Second
	group, err := startProcess(ctx, cmd, false, true, true)
	if err != nil {
		return nil, fmt.Errorf("execute %q: %w", path, err)
	}
	var mu sync.Mutex
	stopped := false
	stop := func() error {
		mu.Lock()
		defer mu.Unlock()
		if stopped {
			return nil
		}
		stopped = true
		// Terminate, then Wait, then release: Cancel must not reach a freed handle.
		return errors.Join(group.terminate(), cmd.Wait(), group.release())
	}
	return stop, nil
}

func checkedOptions(opts Options) (Options, error) {
	if opts.Timeout < 0 {
		return opts, fmt.Errorf("command timeout must not be negative")
	}
	if opts.IdleTimeout < 0 {
		return opts, fmt.Errorf("command idle timeout must not be negative")
	}
	if opts.OutputLimit < 0 {
		return opts, fmt.Errorf("command output limit must not be negative")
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
	idle      *idleWatch
	tail      *tailBuffer
}

func (out *cappedOutput) Write(data []byte) (int, error) {
	out.idle.activity(data)
	if out.tail != nil {
		out.tail.write(data)
	}
	count := min(len(data), out.limit-len(out.data))
	out.data = append(out.data, data[:count]...)
	out.truncated = out.truncated || count < len(data)
	// Keep draining after reaching the limit so a noisy child never blocks.
	return len(data), nil
}

// Environment applies overrides only to the closed name list in DESIGN §6.6.
func Environment(overrides map[string]string) []string {
	allowed := strings.Fields(
		"ALLUSERSPROFILE APPDATA LOCALAPPDATA ProgramData ProgramFiles ProgramFiles(x86) ProgramW6432 CommonProgramFiles CommonProgramFiles(x86) CommonProgramW6432 SystemDrive SystemRoot windir ComSpec PATHEXT HOMEDRIVE HOMEPATH USERPROFILE USERNAME USERDOMAIN COMPUTERNAME PUBLIC OS PROCESSOR_ARCHITECTURE PROCESSOR_IDENTIFIER NUMBER_OF_PROCESSORS " +
			"HOME LOGNAME SHELL TZ LANG LANGUAGE NLSPATH LC_ALL LC_COLLATE LC_CTYPE LC_MESSAGES LC_MONETARY LC_NUMERIC LC_TIME USER LC_ADDRESS LC_IDENTIFICATION LC_MEASUREMENT LC_NAME LC_PAPER LC_TELEPHONE " +
			"XDG_CONFIG_HOME XDG_CACHE_HOME XDG_DATA_HOME XDG_STATE_HOME XDG_RUNTIME_DIR XDG_CONFIG_DIRS XDG_DATA_DIRS " +
			"PATH TEMP TMP TMPDIR " +
			"GOPATH GOCACHE GOMODCACHE GOFLAGS GOTOOLCHAIN GOPROXY HTTPS_PROXY HTTP_PROXY NO_PROXY SSL_CERT_FILE")
	env := make([]string, 0, len(allowed))
	for _, name := range allowed {
		value, ok := overrides[name]
		if !ok {
			value, ok = os.LookupEnv(name)
		}
		if !ok && name == "GOFLAGS" {
			value, ok = "-trimpath", true
		}
		if ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}
