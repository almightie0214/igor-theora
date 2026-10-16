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
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

// A nonempty directory models a path that cannot yet be deleted on either OS.
// Wait for the failed-remove path before allowing deletion, without changing
// the production lock format or relying on Windows-only test code.
func TestExecutionControlRelease(t *testing.T) {
	for _, kind := range []string{"transient", "persistent"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "execution-control.lock")
			marker := filepath.Join(path, "reader")
			writeTestFile(t, marker, "held")
			lock, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { defer close(done); done <- closeExecutionControl(lock) }()
			t.Cleanup(func() { <-done })
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if kind == "transient" {
				awaitExecutionControlClose(t, ctx, done)
				if err := os.Remove(marker); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case err := <-done:
				if kind == "persistent" {
					var failure *os.PathError
					if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &failure) || failure.Path != path {
						t.Fatal("permanent deletion failure lost", err)
					}
					if data, readErr := os.ReadFile(marker); readErr != nil || string(data) != "held" {
						t.Fatal("failed removal changed lock path", string(data), readErr)
					}
				} else if err != nil {
					t.Fatal("transient deletion failure escaped", err)
				} else if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("lock path remains after release", err)
				}
			case <-ctx.Done():
				t.Fatal("lock release did not finish", ctx.Err())
			}
			t.Log(kind, "lock deletion outcome verified")
		})
	}
}

func awaitExecutionControlClose(t *testing.T, ctx context.Context, done <-chan error) {
	stack := make([]byte, 1<<20)
	for {
		for _, trace := range strings.Split(string(stack[:runtime.Stack(stack, true)]), "goroutine ") {
			if strings.Contains(trace, ".closeExecutionControl(") && strings.Contains(trace, ".clock.Wait(") {
				return
			}
		}
		select {
		case err := <-done:
			t.Fatal("lock release returned before reader left", err)
		default:
		}
		if err := (clock{}).Wait(ctx, time.Millisecond); err != nil {
			t.Fatal("lock release never waited for deletion", err)
		}
	}
}

func TestExecutionParentSharesUI(t *testing.T) {
	log := parentContractEvidence(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/run" {
			t.Error(r.URL.Path)
		}
		w.Header().Set("Theora-Execution-Control", "1")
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

func TestExecutionParentUITransition(t *testing.T) {
	for _, contract := range []int{0, 1} {
		t.Run(fmt.Sprint(contract), func(t *testing.T) {
			ctx := context.Background()
			project, s := executionTestProject(t)
			setEndpointContract(t, project, contract)
			seedTask(t, s)
			if _, err := s.SetRunControl(ctx, store.RunControl{Mode: store.ControlUntil, Target: "g"}, nil); err != nil {
				t.Fatal(err)
			}
			// A preparation UI stays alive after its engine exits. Its /run
			// response predates the old-control protection capability marker.
			old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/run" {
					t.Error("parent sent write to preparation console", r.Method, r.URL.Path)
				}
				fmt.Fprint(w, "stopped")
			}))
			defer old.Close()
			opts := parentTestOptions("supported-binary", io.Discard, io.Discard)
			starts, launches := 0, 0
			opts.ui = &parentUIOptions{address: old.URL, start: func(string, string, string, string) (int, func() error, error) {
				starts++
				return 0, func() error { return nil }, nil
			}}
			opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) { launches++; return 0, nil }
			before := projectDBImage(t, project)
			code, err := runParent(ctx, config.Default(project, ""), []string{"run", "--start"}, opts)
			backups, globErr := filepath.Glob(filepath.Join(project, ".theora", "backups", "*.sqlite3"))
			if code != 1 || err == nil || !strings.Contains(err.Error(), "UI") || !strings.Contains(err.Error(), "restart") || starts != 0 || launches != 0 || before != projectDBImage(t, project) || globErr != nil || len(backups) != 0 {
				t.Fatal("unsafe UI allowed cold start effects", code, err, starts, launches, backups, globErr)
			}
			if _, err := os.Stat(runtimePath(project, "halt")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("halt changed on refused transition", err)
			}
			t.Logf("contract %d with live preparation UI: exit 1, restart guidance; DB/mode/target unchanged, no backup/halt/UI start/child launch", contract)
			old.Close() // Operator restarts only the shared UI with the new binary.
			checkParentUIUpgrade(t, project, s, opts)
			if starts != 0 || launches != 1 {
				t.Fatal("supported UI not reused", starts, launches)
			}
		})
	}
}

func TestExecutionParentUIRejectsUnknown(t *testing.T) {
	for _, kind := range []string{"preparing", "error", "redirect", "unresponsive"} {
		t.Run(kind, func(t *testing.T) {
			project, s := executionTestProject(t)
			setEndpointContract(t, project, 0)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Theora-Execution-Control", "1")
				switch kind {
				case "preparing":
					w.Header().Set("Theora-Execution-Control", "0")
				case "error":
					w.WriteHeader(500)
				case "redirect":
					w.Header().Set("Location", "/run")
					w.WriteHeader(302)
				case "unresponsive":
					<-r.Context().Done()
				}
			}))
			defer server.Close()
			opts := parentTestOptions("supported-binary", io.Discard, io.Discard)
			opts.ui.address = server.URL
			opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
				t.Error("unverified UI allowed child launch")
				return 0, nil
			}
			before := projectDBImage(t, project)
			code, err := runParent(context.Background(), config.Default(project, ""), []string{"run"}, opts)
			ctl, readErr := s.ExecutionControl(context.Background())
			if code != 1 || err == nil || readErr != nil || ctl.Contract != 0 || before != projectDBImage(t, project) {
				t.Fatal(kind, code, err, ctl, readErr)
			}
			t.Logf("%s shared UI: rejected before activation; contract 0 and DB unchanged", kind)
		})
	}
}

func checkParentUIUpgrade(t *testing.T, project string, s *store.Store, opts parentOptions) {
	ctx := context.Background()
	control := newConsoleControl(ctx, project, "127.0.0.1:1", newConsoleSignals())
	control.start = func(string, []string, string, string) (int, func() error, error) {
		t.Error("old endpoint launched engine")
		return 0, func() error { return nil }, nil
	}
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = uiHandlerControl(s, project, server.Listener.Addr().String(), control.wake, nil, control)
	server.Start()
	defer server.Close()
	opts.ui.address = server.URL
	code, err := runParent(ctx, config.Default(project, ""), []string{"run"}, opts)
	ctl, readErr := s.ExecutionControl(ctx)
	if code != 0 || err != nil || readErr != nil || ctl.Contract != 1 {
		t.Fatal("supported shared UI prevented activation", code, err, ctl, readErr)
	}
	for _, action := range []string{"start", "stop", "until", "halt", "engine"} {
		path, body := "/run/control", fmt.Sprintf(`{"action":%q}`, action)
		if action == "until" {
			body = `{"action":"until","target":"g"}`
		} else if action == "engine" {
			path, body = "/engine/start", `{}`
		}
		before := projectDBImage(t, project)
		resp, err := http.Post(server.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 409 || !strings.Contains(string(data), "/execution") || before != projectDBImage(t, project) {
			t.Fatal(action, resp.StatusCode, string(data), err)
		}
		if _, err := os.Stat(runtimePath(project, "halt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("old control wrote halt", err)
		}
	}
	t.Log("after UI upgrade: cold start succeeded with contract 1; old start/stop/until/halt/engine endpoints HTTP 409, DB and halt unchanged")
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
		w.Header().Set("Theora-Execution-Control", "1")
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
