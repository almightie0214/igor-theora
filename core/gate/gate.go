package gate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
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

// Zero values select a 30 minute timeout and 1 MiB per output stream. Env overrides only allowed variables.
// Affected selects packages from ChangedFiles when a command uses {affected}; All replaces selection with ./... .
type Options struct {
	Timeout     time.Duration
	IdleTimeout time.Duration
	Clock       interface {
		Now() time.Time
		WithTimeout(context.Context, time.Duration) (context.Context, context.CancelFunc)
	}
	TaskEnv        bool
	OutputLimit    int
	Env            map[string]string
	Affected       []string
	ChangedFiles   []string
	Packages       []string // Always added after affected selection; ignored by All.
	All            bool
	LowIntegrity   bool // Windows Low token; other platforms reject execution.
	Stdin          string
	Observe        func(Progress)
	CommandOptions []CommandOptions // Indexed by commands, excluding affected selection.
}

type CommandOptions struct {
	Dir           string // Empty selects the Run directory; affected selection always uses that directory.
	Label         string
	ExpectFailure bool
	TaskEnv       bool
	LiteralArgs   bool // Auxiliary checks use argv literally, not gate placeholders.
}

// Result is set exactly once, right after the command is appended.
type Progress struct {
	Step, Steps  int
	Argv         []string
	Packages     int
	Done, Failed int
	Next         string
	Result       *CommandResult
}

type commandProgress struct {
	Progress
	observe  func(Progress)
	packages []string
	affected bool
	seen     map[string]bool
	line     []byte
	long     bool
	mu       sync.Mutex
	pending  []Progress
	ready    chan struct{}
}

func newCommandProgress(opts Options, argv []string, step, steps int, packages []string, literal bool) *commandProgress {
	p := &commandProgress{Progress: Progress{Step: step, Steps: steps, Argv: argv}, observe: opts.Observe, packages: packages, seen: make(map[string]bool)}
	_, uses := expandAffected(argv, nil)
	p.affected = uses && !literal
	if p.affected {
		p.Packages = len(packages)
		for _, pkg := range packages {
			if strings.Contains(pkg, "...") {
				p.Packages = 0
			}
		}
		if p.Packages > 0 {
			p.Next = packages[0]
		}
	}
	if p.observe != nil {
		p.ready = make(chan struct{}, 1)
	}
	p.emit(nil)
	return p
}

func (p *commandProgress) emit(result *CommandResult) {
	if p.observe != nil {
		progress := p.Progress
		progress.Result = result
		p.observe(progress)
	}
}

func (p *commandProgress) write(data []byte) {
	for _, ch := range data {
		if ch == '\n' {
			if !p.long {
				p.countLine()
			}
			p.line, p.long = p.line[:0], false
		} else if len(p.line) < 4096 {
			p.line = append(p.line, ch)
		} else {
			p.long = true
		}
	}
}

func (p *commandProgress) countLine() {
	if !p.affected || len(p.line) == 0 || (p.line[0] != 'o' && p.line[0] != 'F' && p.line[0] != '?') {
		return
	}
	fields := strings.Fields(string(p.line))
	if len(fields) < 2 || (fields[0] != "ok" && fields[0] != "FAIL" && fields[0] != "?") || p.seen[fields[1]] {
		return
	}
	p.seen[fields[1]] = true
	p.Done++
	if fields[0] == "FAIL" {
		p.Failed++
	}
	p.Next = ""
	if p.Packages > 0 && p.Done < p.Packages {
		p.Next = p.packages[p.Done]
	}
	// Queue only the display snapshot, never raw output. Observe runs without mu, so neither a callback nor its locks can hold up stdout draining.
	p.mu.Lock()
	p.pending = append(p.pending, p.Progress)
	p.mu.Unlock()
	select {
	case p.ready <- struct{}{}:
	default:
	}
}

func (p *commandProgress) deliver() {
	p.mu.Lock()
	pending := p.pending
	p.pending = nil
	p.mu.Unlock()
	for _, progress := range pending {
		p.observe(progress)
	}
}

func (p *commandProgress) wait(cmd *exec.Cmd, finish func(error) error) error {
	if p == nil || p.observe == nil {
		return finish(cmd.Wait())
	}
	// Wait owns the process lifetime independently of Observe; deliver remaining snapshots before the command Result.
	done := make(chan error, 1)
	go func() { done <- finish(cmd.Wait()) }()
	for {
		select {
		case <-p.ready:
			p.deliver()
		case err := <-done:
			p.deliver()
			return err
		}
	}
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
	Label                            string `json:"label,omitempty"`
	ExpectFailure                    bool   `json:"expect_failure,omitempty"`
	regression                       regressionOutcome
	executionFailed                  bool // runCommand returned an error, independently of the process exit code.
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

func Run(ctx context.Context, dir string, commands [][]string, opts Options) (Report, error) {
	var report Report
	opts, err := checkedOptions(opts)
	if err != nil {
		return report, err
	}
	if opts.Timeout == 0 {
		opts.Timeout = 30 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	steps := len(commands)
	for i, argv := range commands {
		if _, uses := commandArgs(argv, nil, opts, i); uses {
			steps++
			break
		}
	}
	if err := selectAffected(ctx, dir, commands, opts, &report, steps); err != nil {
		return report, err
	}
	for i, argv := range commands {
		var command CommandOptions
		if i < len(opts.CommandOptions) {
			command = opts.CommandOptions[i]
		}
		p := newCommandProgress(opts, argv, len(report.Commands)+1, steps, report.Affected, command.LiteralArgs)
		expanded, uses := commandArgs(argv, report.Affected, opts, i)
		if uses && len(report.Affected) == 0 {
			report.Commands = append(report.Commands, CommandResult{Argv: append([]string(nil), argv...), Skipped: "no affected packages", Label: command.Label, ExpectFailure: command.ExpectFailure})
			p.emit(&report.Commands[len(report.Commands)-1])
			continue
		}
		commandDir := dir
		if command.Dir != "" {
			commandDir = command.Dir
		}
		result, err := runCommand(ctx, commandDir, expanded, opts, p, command)
		report.Commands = append(report.Commands, result)
		p.emit(&report.Commands[len(report.Commands)-1])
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

func selectAffected(ctx context.Context, dir string, commands [][]string, opts Options, report *Report, steps int) error {
	uses := false
	for i, argv := range commands {
		_, found := commandArgs(argv, nil, opts, i)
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
	p := newCommandProgress(opts, opts.Affected, 1, steps, nil, false)
	result, err := RunCommand(ctx, dir, opts.Affected, input)
	report.Commands = append(report.Commands, result)
	p.emit(&report.Commands[len(report.Commands)-1])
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
	report.Affected = addPackages(report.Affected, opts.Packages)
	return nil
}

func addPackages(selected, additional []string) []string {
	if len(additional) == 0 {
		return selected
	}
	seen := make(map[string]bool)
	for _, pkg := range append(selected, additional...) {
		seen[pkg] = true
	}
	selected = selected[:0]
	for pkg := range seen {
		selected = append(selected, pkg)
	}
	sort.Strings(selected)
	return selected
}

func commandArgs(argv, packages []string, opts Options, i int) ([]string, bool) {
	if i < len(opts.CommandOptions) && opts.CommandOptions[i].LiteralArgs {
		return argv, false
	}
	return expandAffected(argv, packages)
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

// Cancellation and timeout errors support errors.Is with the context error.
func RunCommand(ctx context.Context, dir string, argv []string, opts Options) (CommandResult, error) {
	return runCommand(ctx, dir, argv, opts, nil, CommandOptions{})
}

func runCommand(ctx context.Context, dir string, argv []string, opts Options, p *commandProgress, command CommandOptions) (result CommandResult, resultErr error) {
	started := time.Now()
	result = CommandResult{Argv: append([]string(nil), argv...), ExitCode: -1, Label: command.Label, ExpectFailure: command.ExpectFailure}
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
	env := Environment(opts.Env)
	if opts.TaskEnv || command.TaskEnv {
		var cleanup func() error
		env, cleanup, err = taskEnvironment(opts.Env)
		if err != nil {
			return result, err
		}
		defer func() {
			if err := cleanup(); err != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("remove gh configuration directory: %w", err))
			}
		}()
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, env
	if opts.Stdin != "" {
		cmd.Stdin = strings.NewReader(opts.Stdin)
	}
	watch := startIdle(ctx, opts.IdleTimeout, opts.Clock, cancel)
	defer watch.close()
	stdout := cappedOutput{limit: opts.OutputLimit, progress: p, idle: watch}
	stderr := cappedOutput{limit: opts.OutputLimit, idle: watch}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Bound pipe draining if a descendant keeps inherited output handles open.
	cmd.WaitDelay = time.Second
	group, err := startProcess(ctx, cmd, opts.LowIntegrity, false, false)
	if err == nil {
		err = p.wait(cmd, func(err error) error {
			watch.close()
			result.ExitCode = cmd.ProcessState.ExitCode()
			var exit *exec.ExitError
			exited := err == nil || errors.As(err, &exit)
			err = EvaluateCommand(&result, exited, context.Cause(ctx), err)
			return errors.Join(err, group.close())
		})
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	result.Stdout, result.Stderr = stdout.data, stderr.data
	result.StdoutTruncated, result.StderrTruncated = stdout.truncated, stderr.truncated
	result.Duration = time.Since(started)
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
	if opts.Timeout == 0 && opts.IdleTimeout == 0 {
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
	progress  *commandProgress
	idle      *idleWatch
}

func (out *cappedOutput) Write(data []byte) (int, error) {
	out.idle.activity(data)
	if out.progress != nil && out.progress.observe != nil {
		out.progress.write(data)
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
