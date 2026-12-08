package main_test

import (
	"bufio"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
)

// The shared console discards its diagnostics and owns its PID. These two
// observations need the startup error or the identity of a detached child.
func processLoggedConsole(t *testing.T, home, profile, model string) (*testConsole, int, <-chan string) {
	t.Helper()
	cmd := childCLI(t, home, profile, model, "console", "--addr", "127.0.0.1:0")
	cmd.Cancel = nil
	pipe, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := make(chan string, 8)
	stopping := make(chan struct{})
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		defer close(lines)
		s := bufio.NewScanner(pipe)
		for s.Scan() {
			select {
			case lines <- s.Text():
			case <-stopping:
			}
		}
	}()
	stop := sync.OnceFunc(func() {
		close(stopping)
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Error(err)
		}
		<-drained
		if err := cmd.Wait(); err != nil {
			if _, ok := errors.AsType[*exec.ExitError](err); !ok {
				t.Error(err)
			}
		}
	})
	t.Cleanup(stop)
	line := processReceive(t, lines, "console startup")
	login, ok := strings.CutPrefix(line, "console: ")
	base, _, valid := strings.Cut(login, "/login?token=")
	if !ok || !valid || !strings.HasPrefix(base, "http://127.0.0.1:") {
		t.Fatalf("console startup: %s", line)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &testConsole{t: t, base: base, login: login, client: &http.Client{Jar: jar}, stop: stop}
	resp, err := c.client.Get(login)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return c, cmd.Process.Pid, lines
}
