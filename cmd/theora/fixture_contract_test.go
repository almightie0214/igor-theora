package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
)

func TestMain(m *testing.M) {
	accountProfileURLs = profileURLs{claude: "http://127.0.0.1:1/profile", xai: "http://127.0.0.1:1/user"}
	home, err := os.MkdirTemp("", "theora-test-home-")
	if err != nil {
		panic(err)
	}
	for _, key := range []string{"HOME", "USERPROFILE"} {
		if err := os.Setenv(key, home); err != nil {
			panic(err)
		}
	}
	consoleReadRoot = filepath.Join(home, "console-modules")
	if err := console.PrepareModules(consoleReadRoot, "console", "."); err != nil {
		_ = os.RemoveAll(home)
		panic(err)
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		println(err.Error())
		code = 1
	}
	os.Exit(code)
}

// Home settings are shared by every project, so tests using process environment run serially.
func testHome(t *testing.T) {
	owner := os.Getenv("THEORA_TEST_HOME_OWNER")
	if owner == t.Name() {
		return
	}
	// Language contracts deliberately change the same home across their child scenarios.
	if strings.HasPrefix(t.Name(), owner+"/") {
		home, err := os.UserHomeDir()
		if err == nil {
			if _, err := os.Stat(filepath.Join(home, ".theora", "language.json")); err == nil {
				return
			}
		}
	}
	t.Setenv("THEORA_TEST_HOME_OWNER", t.Name())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
}

func acceptTestConnection(t *testing.T, listener net.Listener) net.Conn {
	t.Helper()
	if deadline, ok := contractDeadline(t); ok {
		if err := listener.(*net.TCPListener).SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal("missing wake connection", err)
	}
	return conn
}

func contractDeadline(t *testing.T) (time.Time, bool) {
	t.Helper()
	deadline, ok := t.Deadline()
	if ok {
		deadline = deadline.Add(-time.Until(deadline) / 10)
	}
	return deadline, ok
}

func contractContext(t *testing.T) context.Context {
	t.Helper()
	ctx := t.Context()
	if deadline, ok := contractDeadline(t); ok {
		child, cancel := context.WithDeadline(ctx, deadline)
		t.Cleanup(cancel)
		return child
	}
	return ctx
}

// Cleanup waits must survive the cancellation of t.Context().
func awaitSignal[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	var timeout <-chan time.Time
	if deadline, ok := contractDeadline(t); ok {
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		timeout = timer.C
	}
	select {
	case value := <-ch:
		return value
	case <-timeout:
		t.Fatalf("timeout waiting for channel element from %T", ch)
		var zero T
		return zero
	}
}

func awaitGroup(t *testing.T, group *sync.WaitGroup) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		group.Wait()
		close(done)
	}()
	awaitSignal(t, done)
}
