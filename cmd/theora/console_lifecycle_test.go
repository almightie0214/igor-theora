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
	"strings"
	"testing"
	"time"
)

func TestConsoleUIStopClosesListener(t *testing.T) {
	t.Parallel()
	dir, _ := projectStore(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	wake := testWakeAddress(t)
	go func() { done <- uiAtAddress(ctx, dir, address, wake) }()
	waitUIReady(t, address, fmt.Sprint(os.Getpid()), done)
	if readUIPID(runtimePath(dir, "ui.pid")) != os.Getpid() {
		t.Fatal("UI pid missing")
	}
	req, err := http.NewRequest("POST", "http://"+address+"/ui/stop", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: time.Second}).Do(req)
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
	case <-time.After(6 * time.Second):
		t.Fatal("UI did not stop")
	}
	if _, err := os.Stat(runtimePath(dir, "ui.pid")); !os.IsNotExist(err) {
		t.Fatal("UI pid remained", err)
	}
	listener, err = net.Listen("tcp", address)
	if err != nil {
		t.Fatal("UI listener remained", err)
	}
	listener.Close()
	if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "run.lock")); err != nil {
		t.Fatal("stopped engine", err)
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
	consoleGit(t, dir, "commit", "--allow-empty", "-m", "next")
	next := consoleGit(t, dir, "rev-parse", "HEAD")
	binary := runtimePath(dir, "new.exe")
	writeTestFile(t, binary, "binary")
	writeTestFile(t, runtimePath(dir, "next"), binary)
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
