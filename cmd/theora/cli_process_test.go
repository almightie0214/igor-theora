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
	"slices"
	"strings"
	"testing"
	"time"

	cli "github.com/almightie0214/igor-theora/cmd/theora"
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
	if err := cli.Command(ctx, args, client, os.Stdout); err != nil {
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

// cliStart starts the theora command as a child process; the returned wait gives its output.
func cliStart(t *testing.T, stdin string, args ...string) func() (string, error) {
	t.Helper()
	cmd := cliCommand(t.Context(), t, "", stdin, nil, args...)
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

// cliInstalled is a copy of this binary next to a built theora-worker, as theora is installed.
func cliInstalled(t *testing.T) string {
	t.Helper()
	dir := testdir.New(t)
	exe := filepath.Join(dir, filepath.Base(os.Args[0]))
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, exe, string(data))
	if err := os.Chmod(exe, 0700); err != nil {
		t.Fatal(err)
	}
	testdir.Worker(t, filepath.Join(dir, "theora-worker"+filepath.Ext(exe)))
	return exe
}

// cliConsole runs `theora console` in a child whose provider requests reach model.
// With worker set, the child runs from an installed copy (cliInstalled).
func cliConsole(t *testing.T, home, model string, worker bool) *consoleTest {
	t.Helper()
	exe := ""
	if worker {
		exe = cliInstalled(t)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	// Not t.Context: cleanup stops the console by closing its input.
	cmd := cliCommand(ctx, t, exe, "", []string{"THEORA_HOME=" + home, "THEORA_TEST_CLI_MODEL=" + model}, "console", "--addr", "127.0.0.1:0")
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
	t.Cleanup(func() {
		stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Error("console:", err)
		}
		w.Close()
	})
	stderr := bufio.NewReader(r)
	line, err := stderr.ReadString('\n')
	login, ok := strings.CutPrefix(strings.TrimSpace(line), "console: ")
	if err != nil || !ok {
		t.Fatal(line, err)
	}
	go io.Copy(io.Discard, stderr) // later output must not fill the pipe
	base, _, _ := strings.Cut(login, "/login?token=")
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &consoleTest{t, db, base, home}
}

var cliRegistered = regexp.MustCompile(`T-(\d+) 등록`)

// D2, D32: a console, `theora status` and several `theora task add` start together on a new home
// whose path needs escaping; every one works and the Task numbers have no gap or duplicate.
func TestCLIConcurrentStart(t *testing.T) {
	c := newTaskCLI(t)
	home := filepath.Join(c.home, "한글 #1%")
	t.Setenv("THEORA_HOME", home)
	var waits []func() (string, error)
	for range 3 {
		waits = append(waits, cliStart(t, "", "task", "add", c.path))
	}
	status := cliStart(t, "", "status")
	api := startHomeConsole(t, home)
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
