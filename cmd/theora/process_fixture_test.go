package main_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	cli "github.com/almightie0214/igor-theora/cmd/theora"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

var fixtureDir string

// TestMain runs the copied binary as the model-injected CLI and owns the shared test installation.
func TestMain(m *testing.M) {
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "model-theora" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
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
	code := m.Run()
	if err := fileio.RemoveAll(fixtureDir); err != nil {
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
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		return err
	}
	return os.WriteFile(binaryPath("model-theora"), data, 0700)
})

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
	cmd.Env = append(os.Environ(), "THEORA_HOME="+home, "USERPROFILE="+profile, "HOME="+profile, "THEORA_TEST_CLI_MODEL="+modelURL)
	return cmd
}

// addTaskCLI registers a specification file and returns the task number printed to the terminal.
func addTaskCLI(t *testing.T, home, profile, path string) string {
	t.Helper()
	out, err := childCLI(t, home, profile, "", "task", "add", path).CombinedOutput()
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
	t           *testing.T
	base, login string
	client      *http.Client
	stop        func()
}

// startConsole opens a real loopback console, authenticates with its printed URL, and reaps the process at cleanup.
func startConsole(t *testing.T, home, profile, modelURL string) *testConsole {
	t.Helper()
	cmd := childCLI(t, home, profile, modelURL, "console", "--addr", "127.0.0.1:0")
	// The stop function owns termination and Wait, including during test cleanup.
	cmd.Cancel = nil
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	first := make(chan string, 1)
	go func() {
		lines := bufio.NewReader(stderr)
		line, _ := lines.ReadString('\n')
		first <- line
		io.Copy(io.Discard, lines)
	}()
	stop := sync.OnceFunc(func() {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Error(err)
		}
		if err := cmd.Wait(); err != nil {
			if _, exit := errors.AsType[*exec.ExitError](err); !exit {
				t.Error(err)
			}
		}
	})
	t.Cleanup(stop)
	var line string
	select {
	case line = <-first:
	case <-time.After(20 * time.Second):
		t.Fatal("no startup message from console")
	}
	login, ok := strings.CutPrefix(strings.TrimSpace(line), "console: ")
	if !ok {
		t.Fatalf("console startup: %q", line)
	}
	base, _, ok := strings.Cut(login, "/login?token=")
	if !ok {
		t.Fatalf("console did not publish a login URL: %q", login)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &testConsole{t: t, base: base, login: login, stop: stop, client: &http.Client{Jar: jar}}
	resp, err := c.client.Get(login)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return c
}
