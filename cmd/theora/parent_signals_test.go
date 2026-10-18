package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

func savedParent(t *testing.T, dir string) parentState {
	state, err := readRunState(dir)
	if err != nil {
		t.Fatal(err)
	}
	var parent parentState
	if err := json.Unmarshal(state["parent"], &parent); err != nil {
		t.Fatal(err)
	}
	return parent
}

func TestRunParentStopsBeforeNextChild(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	opts := parentTestOptions("unused", io.Discard, io.Discard)
	calls := 0
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
		calls++
		if err := writeRuntimeSignal(dir, "stop"); err != nil {
			t.Fatal(err)
		}
		return 3, nil
	}
	code, err := runParent(context.Background(), config.Default(dir, ""), []string{"run", "--child"}, opts)
	if code != 0 || err != nil || calls != 1 {
		t.Fatal(code, err, calls)
	}
	if _, err := os.Stat(runtimePath(dir, "stop")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if savedParent(t, dir).PID != 0 {
		t.Fatal("parent pid left behind")
	}
}

func TestRunParentClearsPIDOnExit(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"stop", "error", "cancel"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			opts := parentTestOptions("unused", io.Discard, io.Discard)
			opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
				if savedParent(t, dir).PID != os.Getpid() {
					t.Error("missing live pid")
				}
				if kind == "cancel" {
					cancel()
					return 1, context.Canceled
				}
				if kind == "error" {
					return 2, errors.New("invalid configuration")
				}
				return 0, nil
			}
			code, err := runParent(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts)
			if kind == "error" {
				if code != 2 || err == nil || len(opts.clock.(*parentClock).waits) != 0 {
					t.Fatal(code, err)
				}
				state, err := readRunState(dir)
				if err != nil || !strings.Contains(string(state["parent"]), `"restarts":0,"last_exit":2`) {
					t.Fatalf("state: %s %v", state, err)
				}
			} else if code != 0 || err != nil {
				t.Fatal(code, err)
			}
			if savedParent(t, dir).PID != 0 {
				t.Fatal("parent pid left behind")
			}
		})
	}
}

func TestRunParentRefusesSecondParent(t *testing.T) {
	t.Parallel()
	binary := buildChild(t, `package main
import("os";"io")
func main(){io.Copy(io.Discard,os.Stdin)}`)
	child := exec.Command(binary)
	input, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { input.Close(); child.Wait() }()
	dir := t.TempDir()
	first := parentState{PID: child.Process.Pid, Restarts: 2, Revision: "first"}
	if err := writeParentState(dir, first); err != nil {
		t.Fatal(err)
	}
	if err := writeRuntimeSignal(dir, "stop"); err != nil {
		t.Fatal(err)
	}
	opts := parentTestOptions("unused", io.Discard, io.Discard)
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
		t.Error("second parent launched")
		return 0, nil
	}
	code, err := runParent(context.Background(), config.Default(dir, ""), []string{"run", "--child"}, opts)
	if code != 1 || err == nil {
		t.Fatal(code, err)
	}
	if got := savedParent(t, dir); got != first {
		t.Fatal(got)
	}
	if _, err := os.Stat(runtimePath(dir, "stop")); err != nil {
		t.Fatal(err)
	}
	if err := clearParentPID(dir); err != nil {
		t.Fatal(err)
	}
	if savedParent(t, dir) != first {
		t.Fatal("cleared another parent")
	}
}

func TestRunParentClearsStaleStopFile(t *testing.T) {
	t.Parallel()
	for _, age := range []time.Duration{-time.Second, time.Second, 0} {
		t.Run(age.String(), func(t *testing.T) {
			dir := t.TempDir()
			opts := parentTestOptions("unused", io.Discard, io.Discard)
			if err := writeRuntimeSignal(dir, "stop"); err != nil {
				t.Fatal(err)
			}
			at := opts.clock.Now().Add(age)
			if err := os.Chtimes(runtimePath(dir, "stop"), at, at); err != nil {
				t.Fatal(err)
			}
			calls := 0
			opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) { calls++; return 0, nil }
			code, err := runParent(context.Background(), config.Default(dir, ""), []string{"run", "--child"}, opts)
			want := 0
			if age < 0 {
				want = 1
			}
			if code != 0 || err != nil || calls != want {
				t.Fatal(code, err, calls, want)
			}
		})
	}
}
