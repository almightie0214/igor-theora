package main_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
	cli "github.com/almightie0214/igor-theora/internal/theora"
)

var fixtureDir string

// programs are what else the copied binary is, by its name.
var programs = map[string]func(){
	"agy": runAgentFixture, "grok": runAgentFixture, "muse": runAgentFixture, "fixture-acp": runAgentFixture, "claude": runAgentFixture, "codex": runAgentFixture,
	"explorer": runFileManager, "xdg-open": runFileManager, "srt-win": runPermissionHelper, "model-theora": runModelCLI,
	"microsoft-edge": runLoadingBrowser, "msedge": runLoadingBrowser,
}

// TestMain runs the copied binary as the model-injected CLI and owns the shared test installation.
func TestMain(m *testing.M) {
	testdir.TaskMain()
	if run := programs[strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")]; run != nil {
		run()
		return
	}
	if err := testdir.IsolateTools(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var err error
	fixtureDir, err = testdir.Temp()
	if err != nil {
		panic(err)
	}
	code := 1
	if err = seedProject(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	} else {
		code = m.Run()
	}
	if err := testdir.Finish(fixtureDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

// runModelCLI is the command with a model of the test.
func runModelCLI() {
	prepareCLIProcess()
	ctx, stop := context.WithCancel(context.Background())
	if len(os.Args) > 1 && os.Args[1] == "console" && os.Getenv("THEORA_TEST_CONSOLE_STDIN") == "1" {
		go func() {
			var b [1]byte
			if _, err := os.Stdin.Read(b[:]); err == nil {
				stop()
			}
		}()
	}
	args := os.Args[1:]
	lang.Set(config.CurrentLanguage())
	home, profile, err := cli.Locate(args)
	if err == nil {
		var client *http.Client
		client, err = testdir.ModelClient(os.Getenv("THEORA_TEST_CLI_MODEL"))
		if err == nil {
			err = cli.Command(ctx, args, home, profile, client, os.Stdout)
		}
	}
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// binaryPath names a program in the temporary installation for this platform.
func binaryPath(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(fixtureDir, name)
}

// prepareBinaries builds the product commands and installs one model-injected CLI beside the worker.
var prepareBinaries = sync.OnceValue(func() error {
	cmd := exec.Command("go", "build", "-o", fixtureDir+string(os.PathSeparator), "./cmd/theora", "./cmd/theora-worker")
	cmd.Dir = filepath.Join("..", "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build: %w: %s", err, out)
	}
	return copyExecutable(os.Args[0], binaryPath("model-theora"))
})

func copyExecutable(source, destination string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return testdir.WriteProgram(destination, data)
}

// childCLI prepares a real command with an isolated home, profile, and optional fixture provider.
func childCLI(t *testing.T, home, profile, modelURL string, args ...string) *exec.Cmd {
	t.Helper()
	if err := prepareBinaries(); err != nil {
		t.Fatal(err)
	}
	name := "theora"
	if modelURL != "" {
		name = "model-theora"
	}
	cmd := exec.CommandContext(t.Context(), binaryPath(name), args...)
	endWithTest(cmd)
	cmd.Env = append(os.Environ(), "THEORA_HOME="+home, "USERPROFILE="+profile, "HOME="+profile, "THEORA_TEST_CLI_MODEL="+modelURL)
	return cmd
}

// runTaskCLI runs the command with an isolated model endpoint and real worker.
func runTaskCLI(t *testing.T, home, profile, id string, answer testdir.Answer, env ...string) error {
	t.Helper()
	model := testdir.ModelServer(t, answer)
	cmd := childCLI(t, home, profile, model, "run", id)
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

// addTaskCLI registers a specification file and returns the task number printed to the terminal.
func addTaskCLI(t *testing.T, home, profile, path string, env ...string) string {
	t.Helper()
	cmd := childCLI(t, home, profile, "", "task", "add", path)
	cmd.Env = append(cmd.Env, env...)
	return testdir.AddTask(t, cmd)
}

type processIO func() (uint64, error)

// A standalone Task does work in the root process too.
func trackRun(t *testing.T, run *os.Process) (processIO, func()) {
	t.Helper()
	tree, wait := trackProcessTree(t, run)
	return tree.activity, wait
}

type testConsole struct {
	activity          processIO
	outputMu          sync.Mutex
	recentLines       []string
	outputBytes       uint64
	t                 *testing.T
	base, login, home string
	client            *http.Client
	process           *os.Process
	guard             *os.Process
	// quit ends a console started with a model as a person does; stop and kill end it at once.
	stop, kill, quit func()
	closeSignal      func(bool)
	terminate        func() error
}

// startConsole opens a real loopback console, authenticates with its printed URL, and reaps the process at cleanup.
func startConsole(t *testing.T, home, profile, model string, env ...string) *testConsole {
	t.Helper()
	return launchConsole(t, home, profile, model, nil, env...)
}

func launchConsole(t *testing.T, home, profile, model string, diagnostics chan<- string, env ...string) *testConsole {
	t.Helper()
	cmd := childCLI(t, home, profile, model, "console", "--port", "0")
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "TMP="+profile, "TEMP="+profile)
	}
	cmd.Env = append(cmd.Env, env...)
	return runConsole(t, home, model, cmd, diagnostics)
}

func runConsole(t *testing.T, home, model string, cmd *exec.Cmd, diagnostics chan<- string) *testConsole {
	t.Helper()
	privateConsole(cmd)
	cmd.Cancel = nil
	var shutdown io.WriteCloser
	if model != "" {
		cmd.Env = append(cmd.Env, "THEORA_TEST_CONSOLE_STDIN=1")
		var err error
		shutdown, err = cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
	}
	pipe, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	first := make(chan string, 1)
	stopping := make(chan struct{})
	drained := make(chan struct{})
	c := &testConsole{t: t, process: cmd.Process, terminate: cmd.Process.Kill}
	go c.scanConsole(pipe, first, diagnostics, stopping, drained)
	requireSuccess := false
	kill := sync.OnceFunc(func() {
		close(stopping)
		stage := "graceful shutdown"
		if c.terminate != nil {
			stage = "forced shutdown"
			c.endProcess(c.terminate)
		}
		c.reap(cmd, pipe, drained, stage, requireSuccess)
	})
	// Keep a fallback for failures while attaching the process tree.
	defer func() {
		if c.stop == nil {
			kill()
		}
	}()
	tree, waitChildren := trackProcessTree(t, cmd.Process)
	c.activity = tree.activity
	base, login := testdir.ConsoleAddress(t, receive(t, first, consoleEvents{activity: c.activity}, "console startup"))
	// No conversation or Task can start before the fixture sends its first request.
	guard := pinChild(t, cmd.Process.Pid, cmd.Path, 0)
	children := tree.consoleActivity(t, cmd.Process, guard)
	c.activity = func() (uint64, error) {
		n, err := children()
		c.outputMu.Lock()
		defer c.outputMu.Unlock()
		return n + c.outputBytes, err
	}
	stop := sync.OnceFunc(func() {
		kill()
		waitChildren()
		if guard != nil {
			waitWatcher(t, guard)
		}
	})
	c.stop, c.kill, c.guard = stop, kill, guard
	c.quit = sync.OnceFunc(func() {
		defer stop()
		select {
		case <-stopping:
			return
		default:
		}
		if shutdown != nil {
			if _, err := shutdown.Write([]byte{1}); err != nil {
				t.Error(c.failure("request shutdown", err))
			} else {
				c.terminate, requireSuccess = nil, true
			}
			shutdown.Close()
		}
	})
	t.Cleanup(c.quit)
	c.closeSignal = func(term bool) {
		t.Helper()
		var err error
		if term {
			err = cmd.Process.Signal(syscall.SIGTERM)
		} else {
			err = closeConsoleWindow(t, c.process.Pid)
		}
		if err != nil {
			t.Fatal(err)
		}
		// Windows can end the console before its window-close handler returns.
		c.terminate, requireSuccess = nil, term || runtime.GOOS != "windows"
		stop()
	}
	c.signIn(base, login, home)
	// Registered last, so it runs while the console and the fixture provider still answer.
	t.Cleanup(func() { c.stopTasks(stopping) })
	return c
}

func (c *testConsole) signIn(base, login, home string) {
	c.t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		c.t.Fatal(err)
	}
	c.base, c.login, c.home, c.client = base, login, home, &http.Client{Jar: jar, Transport: c}
	resp, err := c.client.Get(login)
	if err != nil {
		c.t.Fatal(errors.Unwrap(err))
	}
	resp.Body.Close()
}

// stopTasks stops the Tasks still running when the test ends. Their runs are detached, so
// they would outlive the console and the fixture provider. Once stopped, the
// console's address may already belong to another server.
func (c *testConsole) stopTasks(stopping <-chan struct{}) {
	select {
	case <-stopping:
		return
	default:
	}
	tasks, err := c.stopRequest(context.Background(), "")
	if err != nil {
		c.t.Errorf("list Tasks to stop: %v", err)
		return
	}
	for _, task := range tasks {
		if task.Display != "running" && task.Display != "landing" {
			continue
		}
		if _, err := c.stopRequest(context.Background(), task.ID); err != nil {
			c.t.Errorf("stop %s: %v", task.ID, err)
		}
	}
}

// Cleanup runs after t.Context is canceled. Each request has its own idle
// budget, including while the console streams a large task list.
func (c *testConsole) stopRequest(parent context.Context, id string) ([]store.TaskSummary, error) {
	method, path := "GET", "/api/tasks"
	if id != "" {
		method, path = "POST", path+"/"+id+"/stop"
	}
	req, err := http.NewRequestWithContext(parent, method, c.base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Origin", c.base)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if id != "" && resp.StatusCode == http.StatusConflict {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(responseDetail(resp))
	}
	if id != "" {
		return nil, nil
	}
	var tasks []store.TaskSummary
	err = json.NewDecoder(resp.Body).Decode(&tasks)
	return tasks, err
}

func receive[T any](t *testing.T, ch <-chan T, events consoleEvents, what string) T {
	t.Helper()
	value, ok := waitEvent(t, ch, events.stream, events.activity, what)
	if !ok {
		t.Fatalf("stream closed while waiting for %s", what)
	}
	return value
}

// A closed result channel signals process exit; a data stream expects a value.
func waitEvent[T, P any](t *testing.T, result <-chan T, progress <-chan P, activity processIO, what string) (T, bool) {
	t.Helper()
	ctx, cancel := testdir.IdleContext(t.Context(), progress, 30*time.Second, activity)
	defer cancel()
	select {
	case value, ok := <-result:
		return value, ok
	case <-ctx.Done():
		t.Fatalf("waiting for %s: %v", what, context.Cause(ctx))
		var zero T
		return zero, false
	}
}

func (c *testConsole) waitCleanup() {
	c.t.Helper()
	c.waitResult("sandbox cleanup", func() bool {
		var status struct{ Cleaning bool }
		c.get("/api/health", &status)
		return !status.Cleaning
	})
}

// An event prompts a fresh read. Only the requested result ends the wait.
func (c *testConsole) waitResult(what string, ready func() bool) {
	c.t.Helper()
	ctx, cancel := context.WithCancel(c.t.Context())
	defer cancel()
	events := c.events(ctx, "")
	for !ready() {
		if _, ok, err := waitProcessEvent(c.activity, events.stream, 30*time.Second); err != nil || !ok {
			c.t.Fatalf("waiting for %s: stream open=%t, %v", what, ok, err)
		}
	}
}

// Pin the OS object before rechecking its parent and image. Neither a
// recycled PID nor a child gone before the second snapshot is a match.
func pinChild(t *testing.T, parent int, exe string, skip int) *os.Process {
	t.Helper()
	pid := childPID(t, parent, exe, skip)
	if pid == 0 {
		return nil
	}
	proc, err := os.FindProcess(pid)
	if childPID(t, parent, exe, skip) != pid {
		if proc != nil {
			proc.Release()
		}
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return proc
}

func waitProcessEnd(t *testing.T, pid int) {
	t.Helper()
	if err := waitPID(t.Context(), pid); err != nil {
		t.Fatalf("process %d: %v", pid, err)
	}
}

func waitWatcher(t *testing.T, p *os.Process) {
	t.Helper()
	defer p.Release()
	if err := waitExit(context.Background(), p); err != nil {
		t.Errorf("cleanup process %d: %v", p.Pid, errors.Join(err, p.Kill()))
	}
}

func waitExit(parent context.Context, p *os.Process) error {
	ctx, cancel := testdir.IdleContext[struct{}](parent, nil, 30*time.Second, processActivity(p))
	defer cancel()
	return waitPinned(ctx, p)
}

func waitPinned(ctx context.Context, p *os.Process) error {
	var waitErr error
	err := p.WithHandle(func(h uintptr) { waitErr = waitHandle(ctx, h) })
	return errors.Join(err, waitErr)
}

// A short native wait bounds cancellation latency, not process lifetime.
func waitHandle(ctx context.Context, handle uintptr) error {
	for ctx.Err() == nil {
		done, err := pollHandle(handle, 150)
		if done || err != nil {
			return err
		}
	}
	return context.Cause(ctx)
}

func waitProcessEvent[T any](activity processIO, events <-chan T, idle time.Duration) (T, bool, error) {
	select {
	case value, ok := <-events:
		return value, ok, nil
	default:
	}
	ctx, cancel := testdir.IdleContext[struct{}](context.Background(), nil, idle, activity)
	defer cancel()
	select {
	case value, ok := <-events:
		return value, ok, nil
	case <-ctx.Done():
		var zero T
		return zero, false, context.Cause(ctx)
	}
}

// watchRun pins the detached child for exit notification and reaps it on test failure.
func watchRun(t *testing.T, c *testConsole) func() (<-chan struct{}, processIO) {
	t.Helper()
	var child *os.Process
	var waitErr error
	ctx, cancel := context.WithCancel(context.Background())
	exited := make(chan struct{})
	attach := func() (<-chan struct{}, processIO) {
		t.Helper()
		if child != nil {
			return exited, runActivity(c, child)
		}
		skip := 0
		if c.guard != nil {
			skip = c.guard.Pid
		}
		proc := pinChild(t, c.process.Pid, binaryPath("model-theora"), skip)
		if proc == nil {
			return nil, nil
		}
		child = proc
		go func() {
			waitErr = waitPinned(ctx, proc)
			close(exited)
		}()
		return exited, runActivity(c, child)
	}
	t.Cleanup(func() {
		defer cancel()
		if ch, _ := attach(); ch == nil {
			return
		}
		defer func() {
			if err := child.Release(); err != nil {
				t.Error(err)
			}
		}()
		select {
		case <-exited:
		default:
			if err := child.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Error(err)
			}
			if _, _, err := waitProcessEvent(processActivity(child), exited, 30*time.Second); err != nil {
				cancel()
				<-exited
				t.Errorf("reaping detached Task PID %d: %v", child.Pid, err)
				return
			}
		}
		if waitErr != nil {
			t.Error(waitErr)
		}
	})
	return attach
}

func (c *testConsole) endProcess(terminate func() error) {
	if err := terminate(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		c.t.Error(c.failure("terminate", err))
	}
}

// StderrPipe must finish reading before Wait. A child may inherit the writer,
// and closing stderr alone does not guarantee that the console has exited.
func (c *testConsole) reap(cmd *exec.Cmd, pipe io.Closer, drained <-chan struct{}, stage string, requireSuccess bool) {
	_, _, drainErr := waitProcessEvent(c.activity, drained, 30*time.Second)
	if drainErr != nil {
		c.t.Error(c.failure(stage+" draining stderr", drainErr))
		c.endProcess(c.process.Kill)
	}
	done := make(chan error, 1)
	go func() {
		var closeErr error
		if drainErr != nil {
			closeErr = pipe.Close()
		}
		done <- errors.Join(closeErr, cmd.Wait())
	}()
	err, _, idle := waitProcessEvent(c.activity, done, 30*time.Second)
	if idle != nil {
		c.t.Error(c.failure(stage+" waiting for exit", idle))
		c.endProcess(c.process.Kill)
		if _, _, err := waitProcessEvent(c.activity, done, 30*time.Second); err != nil {
			c.t.Error(c.failure("reap after kill", err))
		}
		return
	}
	if _, killed := errors.AsType[*exec.ExitError](err); err != nil && (!killed || requireSuccess || drainErr != nil) {
		c.t.Error(c.failure(stage, err))
	}
}

func (c *testConsole) failure(stage string, err error) error {
	return fmt.Errorf("console PID %d %s: %w\nstderr tail: %s", c.process.Pid, stage, err, c.tail())
}

func (c *testConsole) tail() string {
	c.outputMu.Lock()
	defer c.outputMu.Unlock()
	return strings.Join(c.recentLines, "\n")
}

func (c *testConsole) scanConsole(pipe io.Reader, first chan<- string, diagnostics chan<- string, stopping <-chan struct{}, drained chan<- struct{}) {
	defer close(drained)
	if diagnostics != nil {
		defer close(diagnostics)
	}
	defer close(first)
	s := bufio.NewScanner(pipe)
	if s.Scan() {
		first <- s.Text()
	}
	for s.Scan() {
		if strings.Contains(s.Text(), "/login?") {
			continue
		}
		const keep = 8
		c.outputMu.Lock()
		c.outputBytes += uint64(len(s.Bytes()) + 1)
		if len(c.recentLines) == keep {
			c.recentLines = c.recentLines[1:]
		}
		c.recentLines = append(c.recentLines, s.Text())
		c.outputMu.Unlock()
		if diagnostics == nil {
			continue
		}
		// Preserve buffered shutdown diagnostics without blocking cleanup.
		select {
		case diagnostics <- s.Text():
		default:
			select {
			case diagnostics <- s.Text():
			case <-stopping:
			}
		}
	}
}
