package main_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	cli "github.com/almightie0214/igor-theora/cmd/theora"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// TestCLIProcess is the theora command when a test re-runs this binary as a child.
// THEORA_TEST_CLI_MODEL points every provider host at a fake model server.
func TestCLIProcess(t *testing.T) {
	raw := os.Getenv("THEORA_TEST_CLI_ARGS")
	if raw == "" {
		return
	}
	var args []string
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		t.Fatal(err)
	}
	var client *http.Client
	if model := os.Getenv("THEORA_TEST_CLI_MODEL"); model != "" {
		u, err := url.Parse(model)
		if err != nil {
			t.Fatal(err)
		}
		client = &http.Client{Transport: localTransport{u}}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if args[0] == "console" {
		// The parent closes stdin to stop the console.
		go func() { io.Copy(io.Discard, os.Stdin); cancel() }()
	}
	home, profile, err := cli.Locate(args)
	if err == nil {
		err = cli.Command(ctx, args, home, profile, client, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "theora:", err)
		os.Exit(1)
	}
}

func cliCommand(ctx context.Context, t *testing.T, exe, stdin string, env []string, args ...string) *exec.Cmd {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	if exe == "" {
		exe = os.Args[0]
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestCLIProcess$")
	cmd.Env = append(append(os.Environ(), env...), "THEORA_TEST_CLI_ARGS="+string(raw))
	cmd.Stdin = strings.NewReader(stdin)
	return cmd
}

// placeEnv is the environment that makes a child theora use home and profile.
func placeEnv(home, profile string) []string {
	return []string{"THEORA_HOME=" + home, "USERPROFILE=" + profile, "HOME=" + profile}
}

// cliStart starts the theora command as a child process; the returned wait gives its output.
func cliStart(t *testing.T, env []string, stdin string, args ...string) func() (string, error) {
	t.Helper()
	cmd := cliCommand(t.Context(), t, "", stdin, env, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return func() (string, error) {
		err := cmd.Wait()
		return out.String(), err
	}
}

// cliServer is a fake provider reached for every host the theora command dials.
func cliServer(t *testing.T, handler http.HandlerFunc) (*http.Client, string) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Transport: localTransport{u}}, server.URL
}

func TestMain(m *testing.M) {
	// Git in every test and child process runs without the account's settings.
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Setenv("GIT_ALLOW_PROTOCOL", "file")
	code := m.Run()
	if dir := install.dir; dir != "" {
		if err := fileio.RemoveAll(dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}
	os.Exit(code)
}

// install is a folder built once per test process, as theora is installed: theora-worker,
// console-test (a copy of this test binary), and the task and mcp fixtures beside them.
var install struct {
	once sync.Once
	dir  string
	err  error
}

// installed is the path of name in the install folder.
func installed(t *testing.T, name string) string {
	t.Helper()
	install.once.Do(func() {
		if install.dir, install.err = testdir.Temp(); install.err == nil {
			install.err = buildInstall(install.dir)
		}
	})
	if install.err != nil {
		t.Fatal(install.err)
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(install.dir, name)
}

func buildInstall(dir string) error {
	build := exec.Command("go", "build", "-o", dir+string(filepath.Separator), "./cmd/theora-worker", "./cmd/theora/testdata/task", "./core/taskloop/testdata/mcp")
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("build: %v: %s", err, out)
	}
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		return err
	}
	name := "console-test"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return os.WriteFile(filepath.Join(dir, name), data, 0700)
}

// cliConsole runs `theora console` in a child whose provider requests reach model.
// With worker set, the child runs from the installed copy beside theora-worker.
func cliConsole(t *testing.T, home, profile, model string, worker bool) *consoleTest {
	t.Helper()
	exe := ""
	if worker {
		exe = installed(t, "console-test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	// Not t.Context: cleanup stops the console by closing its input.
	cmd := cliCommand(ctx, t, exe, "", append(placeEnv(home, profile), "THEORA_TEST_CLI_MODEL="+model), "console", "--addr", "127.0.0.1:0")
	cmd.Stdin = nil
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	r, w := io.Pipe()
	cmd.Stderr = w
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// The pipe ends when the console does, so a console that ends early fails the read.
	ended := make(chan error, 1)
	go func() { err := cmd.Wait(); w.Close(); ended <- err }()
	t.Cleanup(func() {
		stdin.Close()
		if err := <-ended; err != nil {
			t.Error("console:", err)
		}
	})
	stderr := bufio.NewReader(r)
	login := consoleLine(t, stderr, func() { cmd.Process.Kill() })
	go io.Copy(io.Discard, stderr) // later output must not fill the pipe
	base, _, _ := strings.Cut(login, "/login?token=")
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &consoleTest{t, db, base, home, profile}
}

// consoleLine reads the line with a starting console's address, which must come first.
// Otherwise stop ends the console and the test fails with what it printed.
func consoleLine(t *testing.T, r *bufio.Reader, stop func()) string {
	t.Helper()
	line, err := r.ReadString('\n')
	login, ok := strings.CutPrefix(strings.TrimSpace(line), "console: ")
	if err != nil || !ok {
		stop()
		t.Fatal("console did not start:", line, err)
	}
	return login
}

var cliRegistered = regexp.MustCompile(`T-(\d+) 등록`)

// D2, D32: a console, `theora status` and several `theora task add` start together on a new home
// whose path needs escaping; every one works and the Task numbers have no gap or duplicate.
func TestCLIConcurrentStart(t *testing.T) {
	t.Parallel()
	c := newTaskCLI(t)
	c.home = filepath.Join(c.home, "한글 #1%")
	env := placeEnv(c.home, c.profile)
	var waits []func() (string, error)
	for range 3 {
		waits = append(waits, cliStart(t, env, "", "task", "add", c.path))
	}
	status := cliStart(t, env, "", "status")
	api := startHomeConsole(t, c.home, c.profile)
	var numbers []string
	for _, wait := range waits {
		out, err := wait()
		m := cliRegistered.FindStringSubmatch(out)
		if err != nil || m == nil {
			t.Fatalf("task add: %s %v", out, err)
		}
		numbers = append(numbers, m[1])
	}
	if out, err := status(); err != nil {
		t.Fatalf("status: %s %v", out, err)
	}
	slices.Sort(numbers)
	if !slices.Equal(numbers, []string{"1", "2", "3"}) {
		t.Fatal(numbers)
	}
	var tasks []struct{ ID string }
	api.getJSON("/api/tasks", &tasks)
	if len(tasks) != 3 {
		t.Fatal(tasks)
	}
	if out := c.command("status"); strings.Count(out, "waiting") != 3 {
		t.Fatal(out)
	}
}
