package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestConsoleUIStopClosesListener(t *testing.T) {
	t.Parallel()
	dir, _ := projectStore(t)
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	address, done := uiTestStart(t, ctx, dir, testWakeAddress(t), nil)
	if readUIPID(runtimePath(dir, "ui.pid")) != os.Getpid() {
		t.Fatal("UI pid missing")
	}
	req, err := http.NewRequest("POST", "http://"+address+"/ui/stop", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal(response.Status)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(18 * time.Second):
		t.Fatal("UI did not stop")
	}
	if _, err := os.Stat(runtimePath(dir, "ui.pid")); !os.IsNotExist(err) {
		t.Fatal("UI pid remained", err)
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal("UI listener remained", err)
	}
	listener.Close()
	if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "run.lock")); err != nil {
		t.Fatal("stopped engine", err)
	}
}

func TestConsoleStartsEngineWithControl(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		action, target string
		want           []string
	}{
		{"start", "", []string{"run", "--start"}},
		{"until", "g/t", []string{"run", "--until", "g/t"}},
		{"until", "g", []string{"run", "--until", "g"}},
	} {
		t.Run(tc.action+tc.target, func(t *testing.T) {
			dir, s, c, h := writeConsole(t)
			seedTask(t, s)
			c.wake = "invalid address" // No network endpoint; wake fails address validation.
			c.executable = func() (string, error) { return "current.exe", nil }
			waited := make(chan struct{})
			defer close(waited)
			calls := 0
			c.start = func(binary string, args []string, project, log string) (int, func() error, error) {
				calls++
				if binary != "current.exe" || project != dir || log != "run.log" || !reflect.DeepEqual(args, tc.want) {
					t.Fatal(binary, args, project, log)
				}
				return os.Getpid(), func() error { <-waited; return nil }, nil
			}
			r := consolePost(h, "/run/control", fmt.Sprintf(`{"action":%q,"target":%q}`, tc.action, tc.target))
			if r.Code != 200 || calls != 1 {
				t.Fatal(r.Code, r.Body, calls)
			}
		})
	}
}

func TestConsoleProcessControlArguments(t *testing.T) {
	t.Parallel()
	binary := buildChild(t, `package main
import("encoding/json";"os")
func main(){json.NewEncoder(os.Stdout).Encode(os.Args[1:])}`)
	dir := t.TempDir()
	args := []string{"run", "--until", "g/t"}
	_, wait, err := startConsoleCommand(binary, args, dir, "run.log")
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(runtimePath(dir, "run.log"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := json.Unmarshal([]byte(strings.SplitN(string(data), "\n", 2)[0]), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"run", "--until", "g/t", "--project", dir}) {
		t.Fatal(got)
	}
}

func TestConsoleProcessLogsExit(t *testing.T) {
	t.Parallel()
	binary := buildChild(t, `package main
import "os"
func main(){os.Exit(7)}`)
	dir := t.TempDir()
	pid, wait, err := startConsoleProcess(binary, "run", dir, "run.log")
	if err != nil || pid <= 0 {
		t.Fatal(pid, err)
	}
	if err := wait(); err == nil {
		t.Fatal("expected exit 7")
	}
	data, err := os.ReadFile(runtimePath(dir, "run.log"))
	if err != nil {
		t.Fatal(err)
	}
	var row struct {
		Exit    int    `json:"exit"`
		Command string `json:"command"`
	}
	if err := json.Unmarshal(data, &row); err != nil || row.Exit != 7 || row.Command != "run" {
		t.Fatal(string(data), err)
	}
	if _, _, err := startConsoleProcess(filepath.Join(dir, "absent"), "run", dir, "run.log"); err == nil {
		t.Fatal("missing executable accepted")
	}
}

func consoleGit(t *testing.T, dir string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s %v", args, data, err)
	}
	return strings.TrimSpace(string(data))
}

func TestConsoleUIRestartOnlyMovesForward(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	old := consoleGit(t, dir, "rev-parse", "HEAD")
	consoleGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "--allow-empty", "-m", "next")
	next := consoleGit(t, dir, "rev-parse", "HEAD")
	binary := runtimePath(dir, "new.exe")
	writeTestFile(t, binary, "binary")
	writeTestFile(t, runtimePath(dir, "next"), binary)
	consoleRevisionFile(t, binary, next)
	ctx := context.Background()
	if !consoleNextReadyFrom(ctx, dir, old, next) {
		t.Fatal("new UI not offered")
	}
	for _, pair := range [][2]string{{next, old}, {old, old}, {"", next}, {old, "not-a-revision"}} {
		if consoleNextReadyFrom(ctx, dir, pair[0], pair[1]) {
			t.Fatal("invalid UI update offered", pair)
		}
	}
	if err := os.Remove(binary); err != nil {
		t.Fatal(err)
	}
	if consoleNextReadyFrom(ctx, dir, old, next) {
		t.Fatal("missing binary offered")
	}
	outside := filepath.Join(t.TempDir(), "outside.exe")
	writeTestFile(t, outside, "binary")
	writeTestFile(t, runtimePath(dir, "next"), outside)
	if consoleNextReadyFrom(ctx, dir, old, next) {
		t.Fatal("outside binary offered")
	}
}
