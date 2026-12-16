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

	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
	cli "github.com/almightie0214/igor-theora/internal/theora"
)

var fixtureDir string

// TestMain runs the copied binary as the model-injected CLI and owns the shared test installation.
func TestMain(m *testing.M) {
	switch strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") {
	case "explorer", "xdg-open":
		runFileManager()
		return
	case "srt-win":
		runPermissionHelper()
		return
	case "model-theora":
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
	if err := testdir.RemoveInstallation(fixtureDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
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
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("task add: %s: %v", out, err)
	}
	for word := range strings.FieldsSeq(string(out)) {
		if strings.HasPrefix(word, "T-") {
			return word
		}
	}
	t.Fatalf("no task number in %q", out)
	return ""
}

type testConsole struct {
	recentLines       []string // Read only after stderr is drained.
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
	cmd.Env = append(cmd.Env, env...)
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
	go scanConsole(pipe, first, diagnostics, stopping, drained, &c.recentLines)
	requireSuccess := false
	kill := sync.OnceFunc(func() {
		close(stopping)
		if c.terminate != nil {
			if err := c.terminate(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Error(err)
			}
		}
		<-drained
		if err := cmd.Wait(); err != nil {
			if _, ok := errors.AsType[*exec.ExitError](err); !ok || requireSuccess {
				t.Errorf("console: %v · %s", err, strings.Join(c.recentLines, "\n"))
			}
		}
	})
	t.Cleanup(kill)
	base, login := consoleAddress(t, receive(t, first, nil, "console startup"))
	// No conversation or Task can start before the fixture sends its first request.
	guard := pinChild(t, cmd.Process.Pid, cmd.Path, 0)
	waitChildren := trackConsole(t, cmd.Process)
	stop := sync.OnceFunc(func() {
		kill()
		waitChildren()
		if guard != nil {
			waitWatcher(t, guard)
		}
	})
	quit := sync.OnceFunc(func() {
		if shutdown != nil {
			if _, err := shutdown.Write([]byte{1}); err == nil {
				<-drained
				c.terminate, requireSuccess = nil, true
			}
			shutdown.Close()
		}
		stop()
	})
	t.Cleanup(quit)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c.base, c.login, c.home, c.client = base, login, home, &http.Client{Jar: jar}
	c.stop, c.kill, c.quit, c.guard = stop, kill, quit, guard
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
		if _, _, err := waitProcessEvent(cmd.Process, drained); err != nil {
			t.Fatalf("console close: %v", err)
		}
		// Windows can end the console before its window-close handler returns.
		c.terminate, requireSuccess = nil, term || runtime.GOOS != "windows"
		stop()
	}
	resp, err := c.client.Get(login)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	// Registered last, so it runs while the console and the fixture provider still answer.
	t.Cleanup(func() { c.stopTasks(stopping) })
	return c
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
	var requested []string
	for _, task := range tasks {
		if task.Display != "running" && task.Display != "landing" {
			continue
		}
		if _, err := c.stopRequest(context.Background(), task.ID); err != nil {
			c.t.Errorf("stop %s: %v", task.ID, err)
			continue
		}
		requested = append(requested, task.ID)
	}
	for _, id := range requested {
		if err := c.waitStopped(context.Background(), id); err != nil {
			c.t.Errorf("stop %s: %v", id, err)
		}
	}
}

// Cleanup runs after t.Context is canceled. Each request has its own idle
// budget, including while the console streams a large task list.
func (c *testConsole) stopRequest(parent context.Context, id string) ([]store.TaskSummary, error) {
	activity := make(testdir.OutputActivity, 1)
	ctx, cancel := testdir.IdleContext(parent, activity, 30*time.Second)
	defer cancel()
	method, path := "GET", "/api/tasks"
	if id != "" {
		method, path = "POST", path+"/"+id+"/stop"
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, nil)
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
	err = json.NewDecoder(io.TeeReader(resp.Body, activity)).Decode(&tasks)
	return tasks, err
}

// Subscribe before the first read. Only progress on this Task renews the
// wait. A reset means the stream skipped events, so read the list again.
func (c *testConsole) waitStopped(parent context.Context, id string) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	connect := time.AfterFunc(30*time.Second, cancel)
	events := c.events(ctx, "")
	connect.Stop()
	for {
		tasks, err := c.stopRequest(ctx, "")
		if err != nil {
			return err
		}
		for _, task := range tasks {
			if task.ID == id && (task.Status == "stopped" || task.Display != "running" && task.Display != "landing") {
				return nil
			}
		}
		if err := waitTaskChange(ctx, events, id); err != nil {
			return err
		}
	}
}

func waitTaskChange(ctx context.Context, events <-chan consoleEvent, id string) error {
	idle := time.NewTimer(30 * time.Second)
	defer idle.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-idle.C:
			return fmt.Errorf("no progress waiting for %s to stop", id)
		case event, ok := <-events:
			if !ok {
				return errors.New("event stream closed before Task stopped")
			}
			if event.Kind == "reset" {
				return nil
			}
			var row store.Event
			if json.Unmarshal([]byte(event.Data), &row) == nil && row.Task == id {
				if event.Kind == "task_status" {
					return nil
				}
				idle.Reset(30 * time.Second)
			}
		}
	}
}

func receive[T any](t *testing.T, ch <-chan T, events <-chan consoleEvent, what string) T {
	t.Helper()
	value, ok := waitEvent(t, ch, events, what)
	if !ok {
		t.Fatalf("stream closed while waiting for %s", what)
	}
	return value
}

// A closed result channel signals process exit; a data stream expects a value.
func waitEvent[T, P any](t *testing.T, result <-chan T, progress <-chan P, what string) (T, bool) {
	t.Helper()
	ctx, cancel := testdir.IdleContext(t.Context(), progress, 30*time.Second)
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
		if _, ok, err := waitProcessEvent(c.process, events); err != nil || !ok {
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

func waitWatcher(t *testing.T, p *os.Process) {
	t.Helper()
	defer p.Release()
	done := make(chan error, 1)
	go func() {
		var waitErr error
		err := p.WithHandle(func(h uintptr) { waitErr = waitHandle(h) })
		done <- errors.Join(err, waitErr)
	}()
	err, _, idle := waitProcessEvent(p, done)
	if idle != nil {
		err = errors.Join(idle, p.Kill())
	}
	if err != nil {
		t.Errorf("cleanup process %d: %v", p.Pid, err)
	}
}

// Sample I/O only after a full quiet interval. Each advance extends the wait.
func waitProcessEvent[T any](p *os.Process, events <-chan T) (T, bool, error) {
	const idle = 30 * time.Second
	previous := processActivity(p)
	timer := time.NewTimer(idle)
	defer timer.Stop()
	for {
		select {
		case value, ok := <-events:
			return value, ok, nil
		case <-timer.C:
			now := processActivity(p)
			if now == previous {
				var zero T
				return zero, false, fmt.Errorf("process %d made no progress for %s", p.Pid, idle)
			}
			previous = now
			timer.Reset(idle)
		}
	}
}

// watchRun pins the detached child for exit notification and reaps it on test failure.
func watchRun(t *testing.T, c *testConsole) func() <-chan struct{} {
	t.Helper()
	var child *os.Process
	var waitErr error
	exited := make(chan struct{})
	attach := func() <-chan struct{} {
		t.Helper()
		if child != nil {
			return exited
		}
		skip := 0
		if c.guard != nil {
			skip = c.guard.Pid
		}
		proc := pinChild(t, c.process.Pid, binaryPath("model-theora"), skip)
		if proc == nil {
			return nil
		}
		child = proc
		go func() {
			var pollErr error
			err := proc.WithHandle(func(h uintptr) { pollErr = waitHandle(h) })
			waitErr = errors.Join(err, pollErr)
			close(exited)
		}()
		return exited
	}
	t.Cleanup(func() {
		if attach() == nil {
			return
		}
		select {
		case <-exited:
		default:
			if err := child.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
				t.Error(err)
			}
			<-exited
		}
		if waitErr != nil {
			t.Error(waitErr)
		}
		if err := child.Release(); err != nil {
			t.Error(err)
		}
	})
	return attach
}

func consoleAddress(t *testing.T, line string) (string, string) {
	t.Helper()
	login, ok := strings.CutPrefix(line, "console: ")
	base, _, valid := strings.Cut(login, "/login?code=")
	if !ok || !valid || !strings.HasPrefix(base, "http://127.0.0.1:") {
		if strings.Contains(line, "/login?") {
			t.Fatal("unexpected console login address")
		}
		t.Fatalf("console startup: %s", line)
	}
	return base, login
}

func scanConsole(pipe io.Reader, first chan<- string, diagnostics chan<- string, stopping <-chan struct{}, drained chan<- struct{}, recent *[]string) {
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
		if len(*recent) == keep {
			*recent = (*recent)[1:]
		}
		*recent = append(*recent, s.Text())
		if diagnostics == nil {
			continue
		}
		select {
		case diagnostics <- s.Text():
		case <-stopping:
		}
	}
}
