package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestUIStopCommand(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"normal", "still alive", "no response", "wrong server", "missing", "dead", "refused"} {
		t.Run(kind, func(t *testing.T) { testUIStop(t, kind) })
	}
	a, err := parseArguments([]string{"ui", "stop", "--project", t.TempDir()}, t.TempDir())
	if err != nil || a.command != "ui stop" {
		t.Fatal(a, err)
	}
}

func testUIStop(t *testing.T, kind string) {
	path := filepath.Join(t.TempDir(), "ui.pid")
	if kind != "missing" {
		writeTestFile(t, path, "42")
	}
	received := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/ui/stop" || r.Header.Get("Origin") != "" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("invalid stop request")
		}
		received <- struct{}{}
		if kind == "no response" {
			<-release
			return
		}
		if kind == "wrong server" {
			http.Error(w, "not UI", 403)
			return
		}
		io.WriteString(w, `{}`)
	}))
	defer server.Close()
	defer close(release)
	address := strings.TrimPrefix(server.URL, "http://")
	if kind == "refused" {
		server.Close()
	}
	kills := 0
	opts := uiStopOptions{address: address, path: path, timeout: 100 * time.Millisecond, alive: func(int) bool { return kind != "dead" }, kill: func(int) error { kills++; return nil }, wait: func(context.Context, int) bool { return kind == "normal" }}
	err := stopUIAt(context.Background(), opts)
	success := kind == "normal" || kind == "still alive" || kind == "no response"
	if (err == nil) != success {
		t.Fatal(err)
	}
	wantKills := 0
	if kind == "still alive" || kind == "no response" {
		wantKills = 1
	}
	if kills != wantKills {
		t.Fatal("kills", kills)
	}
	if kind == "missing" || kind == "dead" || kind == "refused" {
		select {
		case <-received:
			t.Fatal("unexpected request")
		default:
		}
	}
	if kind != "wrong server" {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("pid file", err)
		}
	}
}

func TestUIStopRefusedLeavesUnrelatedChildAlive(t *testing.T) {
	t.Parallel()
	binary := buildChild(t, `package main
import("os";"io")
func main(){io.Copy(io.Discard,os.Stdin)}`)
	cmd := exec.Command(binary)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { input.Close(); cmd.Wait() }()
	path := filepath.Join(t.TempDir(), "ui.pid")
	writeTestFile(t, path, strconv.Itoa(cmd.Process.Pid))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	opts := uiStopOptions{address: address, path: path, timeout: time.Second, alive: processAlive, kill: func(int) error { t.Error("attempted kill after refused connection"); return nil }, wait: waitUIExit}
	if err := stopUIAt(context.Background(), opts); err == nil {
		t.Fatal("refused connection accepted")
	}
	if !processAlive(cmd.Process.Pid) {
		t.Fatal("unrelated child died")
	}
}

func TestConsoleUIStopAndPIDOwnership(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	out := consolePost(h, "/ui/stop", `{}`)
	if out.Code != 200 || !out.Flushed {
		t.Fatal(out.Code, "response must flush before stop")
	}
	select {
	case next := <-c.exit:
		if next != "" {
			t.Fatal(next)
		}
	default:
		t.Fatal("missing shutdown request")
	}
	path := runtimePath(dir, "ui.pid")
	writeTestFile(t, path, "123")
	removeUIPID(path, 456)
	if readUIPID(path) != 123 {
		t.Fatal("removed another UI pid")
	}
	removeUIPID(path, 123)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if out := consolePost(h, "/ui/restart", `{}`); out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
}
