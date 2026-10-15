package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

func TestExecutionParentSharesUI(t *testing.T) {
	log := parentContractEvidence(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/run" {
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, "another project's console")
	}))
	defer server.Close()
	for i := 0; i < 2; i++ {
		project, _ := executionTestProject(t)
		opts := parentTestOptions("supporting", io.Discard, io.Discard)
		opts.ui = &parentUIOptions{address: server.URL, pidPath: runtimePath(project, "ui.pid"), start: func(string, string, string, string) (int, func() error, error) {
			t.Error("started duplicate shared console")
			return 0, func() error { return nil }, nil
		}}
		opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) { return 0, nil }
		code, err := runParent(context.Background(), config.Default(project, ""), []string{"run"}, opts)
		if code != 0 || err != nil {
			t.Fatal(code, err)
		}
	}
	log("two project parents reused one responding shared UI without local ui.pid; duplicate starts=0")
}

func TestRunParentStartsUIWhenAbsent(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"absent", "alive", "stale", "no-http", "start-fails"} {
		t.Run(kind, func(t *testing.T) { checkParentUIStart(t, kind) })
	}
}

func checkParentUIStart(t *testing.T, kind string) {
	project := t.TempDir()
	var logs bytes.Buffer
	opts := parentTestOptions("first-binary", io.Discard, &logs)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/run" {
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, "stopped")
	}))
	defer server.Close()
	opts.ui = &parentUIOptions{address: server.URL, pidPath: runtimePath(project, "injected-ui.pid")}
	if kind == "alive" || kind == "no-http" {
		writeTestFile(t, opts.ui.pidPath, fmt.Sprint(os.Getpid()))
	}
	if kind == "stale" {
		writeTestFile(t, opts.ui.pidPath, "0")
	}
	if kind != "alive" {
		server.Close()
	}
	started, children := 0, 0
	waited, finish, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	opts.ui.start = func(binary, command, path, log string) (int, func() error, error) {
		started++
		if children != 0 || binary != opts.binary || command != "ui" || path != project || log != "ui.log" {
			t.Errorf("UI launch: %s %s %s %s, children %d", binary, command, path, log, children)
		}
		if kind == "start-fails" {
			return 0, nil, errors.New("injected UI start failure")
		}
		return 123, func() error { close(waited); <-finish; close(done); return nil }, nil
	}
	next := runtimePath(project, "second-binary")
	writeTestFile(t, next, "binary")
	writeTestFile(t, runtimePath(project, "next"), next)
	opts.launch = func(binary string, _ []string, _ parentOptions, _ *childStderr) (int, error) {
		children++
		if children == 1 {
			if binary != opts.binary {
				t.Error(binary)
			}
			return 3, nil
		}
		if binary != next {
			t.Error(binary, next)
		}
		return 0, nil
	}
	code, err := runParent(context.Background(), config.Default(project, ""), []string{"run", "--child"}, opts)
	want := 1
	if kind == "alive" {
		want = 0
	}
	if code != 0 || err != nil || started != want || children != 2 {
		t.Fatal(code, err, started, children)
	}
	if kind == "start-fails" {
		if !strings.Contains(logs.String(), "WARN") {
			t.Fatal(logs.String())
		}
	} else if started == 1 {
		// The parent returned while its one UI Wait is still blocked. No supervision,
		// cancellation, second start or UI shutdown occurs on child replacement.
		select {
		case <-waited:
		case <-time.After(3 * time.Second):
			t.Fatal("missing UI Wait")
		}
		close(finish)
		<-done
	}
}
