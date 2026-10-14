package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

type parentStopClock struct {
	parentClock
	err    error
	cancel context.CancelFunc
}

func (c *parentStopClock) Wait(ctx context.Context, d time.Duration) error {
	if c.cancel != nil {
		c.cancel()
		return ctx.Err()
	}
	return c.err
}

func readParentTestState(t *testing.T, project string) parentState {
	raw, err := readRunState(project)
	if err != nil {
		t.Fatal(err)
	}
	var state parentState
	if err := json.Unmarshal(raw["parent"], &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestParentRecordsStopReason(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, reason                string
		code, last, restarts, calls int
	}{
		{"stop-before", "user", 0, 0, 0, 0},
		{"cancel-before", "user", 0, 0, 0, 0},
		{"stop-child", "user", 0, 1, 0, 1},
		{"cancel-child", "user", 0, 1, 0, 1},
		{"cancel-wait", "user", 0, 1, 1, 1},
		{"retry-error", "exit", 1, 1, 0, 1},
		{"code2", "exit", 2, 2, 0, 1},
		{"next-missing", "exit", 1, 3, 0, 1},
		{"next-invalid", "exit", 1, 3, 0, 1},
		{"maestro", "maestro", 1, 1, 2, 3},
		{"port", "port", 1, 1, 0, 1},
		{"zero", "exit", 0, 0, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, s := projectStore(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			opts := parentStopOptions(t, dir, s, tc.name, cancel)
			calls := 0
			launch := opts.launch
			opts.launch = func(binary string, args []string, options parentOptions, tail *childStderr) (int, error) {
				calls++
				state := readParentTestState(t, dir)
				if state.StoppedAt != "" || state.StopReason != "" {
					t.Fatalf("stale stop during child launch: %+v", state)
				}
				return launch(binary, args, options, tail)
			}
			code, err := runParent(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts)
			if code != tc.code || calls != tc.calls || (code != 0 && tc.name != "code2" && err == nil) {
				t.Fatalf("result: %d %v calls=%d", code, err, calls)
			}
			state := readParentTestState(t, dir)
			if state.StopReason != tc.reason || state.StoppedAt != opts.clock.Now().UTC().Format(time.RFC3339Nano) || state.PID != 0 || state.LastExit != tc.last || state.Restarts != tc.restarts {
				t.Fatalf("after pid cleanup: %+v", state)
			}
			ctl, err := s.RunControl(context.Background())
			if err != nil || ctl.Mode != store.ControlStopped {
				t.Fatalf("run-control must remain stopped, independent of parent reason: %+v %v", ctl, err)
			}
		})
	}
}

func parentStopOptions(t *testing.T, dir string, s *store.Store, name string, cancel context.CancelFunc) parentOptions {
	opts := parentTestOptions("fixture", io.Discard, io.Discard)
	// A prior stop must be gone before the new child starts.
	if err := writeParentState(dir, parentState{StoppedAt: "2025-01-01T00:00:00Z", StopReason: "port"}); err != nil {
		t.Fatal(err)
	}
	switch name {
	case "stop-before":
		opts.ui.start = func(string, string, string, string) (int, func() error, error) {
			if err := writeRuntimeSignal(dir, "stop"); err != nil {
				t.Fatal(err)
			}
			return 0, func() error { return nil }, nil
		}
	case "cancel-before":
		opts.ui.start = func(string, string, string, string) (int, func() error, error) {
			cancel()
			return 0, func() error { return nil }, nil
		}
	case "retry-error":
		opts.clock = &parentStopClock{parentClock: *opts.clock.(*parentClock), err: errors.New("wait failed")}
	case "cancel-wait":
		opts.clock = &parentStopClock{parentClock: *opts.clock.(*parentClock), cancel: cancel}
	case "maestro":
		seedTask(t, s)
		seedRun(t, s, "implement", 1)
		opts.deps = func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error) {
			return engine.Deps{Store: s}, func() error { return nil }, nil
		}
		opts.once = func(context.Context, engine.Deps, engine.Trigger) error {
			return &engine.ErrMaestroResult{Action: "escalate", Reason: "operator needed"}
		}
	}
	opts.launch = func(_ string, _ []string, _ parentOptions, tail *childStderr) (int, error) {
		return parentStopChild(t, dir, name, cancel, tail)
	}
	return opts
}

func parentStopChild(t *testing.T, dir, name string, cancel context.CancelFunc, tail *childStderr) (int, error) {
	switch name {
	case "stop-child":
		if err := writeRuntimeSignal(dir, "stop"); err != nil {
			t.Fatal(err)
		}
	case "cancel-child":
		cancel()
	case "code2":
		return 2, errors.New("bad child config")
	case "next-invalid":
		writeTestFile(t, runtimePath(dir, "next"), "invalid binary")
		return 3, nil
	case "next-missing":
		return 3, nil
	case "port":
		if _, err := tail.Write([]byte(" 포트를 쓰는 프로세스를 종료하라")); err != nil {
			t.Fatal(err)
		}
	case "zero":
		return 0, nil
	}
	return 1, errors.New("child failed")
}

func TestParentStopRecordWriteFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	opts := parentTestOptions("fixture", io.Discard, io.Discard)
	opts.launch = func(_ string, _ []string, _ parentOptions, _ *childStderr) (int, error) {
		// A file in place of the data directory prevents state publication.
		path := filepath.Join(dir, ".theora", "data")
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, path, "not a directory")
		return 2, errors.New("child failed")
	}
	code, err := runParent(context.Background(), config.Default(dir, ""), []string{"run", "--child"}, opts)
	if code != 1 || err == nil {
		t.Fatal(code, err)
	}
}
