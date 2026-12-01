package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestParentSupervise(t *testing.T) {
	testHome(t)
	t.Run("internal-cold-arguments", func(t *testing.T) {
		for _, args := range [][]string{{"run", "--cold-start", "1"}, {"run", "--child", "--cold-start", "0"}} {
			if _, err := parseArguments(args, t.TempDir()); err == nil {
				t.Fatalf("accepted %v", args)
			}
		}
	})
	t.Run("process-only", parentProcessOnly)
	t.Run("cold-child-retry", parentColdChildRetry)
	t.Run("independent-writers", parentIndependentWriters)
	t.Run("exit-interpretation-log", parentExitLog)
}

func parentExitLog(t *testing.T) {
	for _, tc := range []struct {
		name, stopReason string
		codes            []int
		actions          []string
		finalCode        int
	}{
		{name: "normal", codes: []int{0}, actions: []string{"stop"}, stopReason: "exit"},
		{name: "configuration", codes: []int{2}, actions: []string{"config"}, finalCode: 2},
		{name: "exit three retries", codes: []int{3, 0}, actions: []string{"retry", "stop"}},
		{name: "error", codes: []int{1, 0}, actions: []string{"retry", "stop"}},
		{name: "stop file", codes: []int{3}, actions: []string{"stop"}, stopReason: "user"},
		{name: "busy port", codes: []int{1}, actions: []string{"stop"}, stopReason: "port", finalCode: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testHome(t)
			dir := t.TempDir()
			var output bytes.Buffer
			opts := parentTestOptions(t, "fake", io.Discard, io.Discard)
			opts.logger = slog.New(slog.NewJSONHandler(&output, nil))
			calls := 0
			opts.launch = func(_ string, _ []string, _ parentOptions, tail *childStderr) (int, error) {
				if calls >= len(tc.codes) {
					t.Fatal("unexpected child launch", calls)
				}
				if tc.stopReason == "user" {
					if err := writeRuntimeSignal(dir, "stop"); err != nil {
						t.Fatal(err)
					}
				}
				if tc.stopReason == "port" {
					fmt.Fprintln(tail, "7471 포트를 쓰는 프로세스를 종료하라: busy")
				}
				opts.clock.(*parentClock).at = opts.clock.Now().Add(1250 * time.Millisecond)
				code := tc.codes[calls]
				calls++
				return code, nil
			}
			code, err := superviseChildren(contractContext(t), config.Default(dir, ""), []string{"run", "--child"}, opts)
			if code != tc.finalCode || err != nil || calls != len(tc.codes) {
				t.Fatal(code, err, calls, output.String())
			}
			records := parentExitRecords(t, output.String())
			if len(records) != len(tc.actions) {
				t.Fatalf("launch records = %v, want %v; logs: %s", records, tc.actions, output.String())
			}
			for i, record := range records {
				reason := ""
				if tc.actions[i] == "stop" {
					reason = tc.stopReason
					if reason == "" {
						reason = "exit"
					}
				}
				if record["action"] != tc.actions[i] || record["stop_reason"] != reason || record["code"] != float64(tc.codes[i]) || record["elapsed_ms"] != float64(1250) || record["level"] != "INFO" {
					t.Fatalf("launch %d: %v; want action %s, reason %s, code %d, elapsed 1250", i, record, tc.actions[i], reason, tc.codes[i])
				}
			}
		})
	}
}

func parentExitRecords(t *testing.T, output string) []map[string]any {
	var records []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err, line)
		}
		if record["msg"] == "child exited" {
			records = append(records, record)
		}
	}
	return records
}

func parentProcessOnly(t *testing.T) {
	testHome(t)
	dir := t.TempDir()
	// A Store open on this path must fail, even if no query is made.
	if err := os.MkdirAll(filepath.Join(dir, ".theora", "data", "core.sqlite3"), 0700); err != nil {
		t.Fatal(err)
	}
	opts := parentTestOptions(t, "fake", io.Discard, io.Discard)
	opts.launch = func(_ string, args []string, _ parentOptions, _ *childStderr) (int, error) {
		a, err := parseArguments(args, dir)
		if err != nil || a.coldStart != os.Getpid() {
			t.Fatal(a, err)
		}
		return 0, nil
	}
	if code, err := runParent(contractContext(t), config.Default(dir, ""), []string{"run", "--child"}, opts); code != 0 || err != nil {
		t.Fatal(code, err)
	}
}

func parentColdChildRetry(t *testing.T) {
	testHome(t)
	dir, s := executionTestProject(t)
	ctx := contractContext(t)
	seedTask(t, s)
	projectionSQL(t, dir, `CREATE TRIGGER fail_cold BEFORE UPDATE ON run_control BEGIN SELECT RAISE(ABORT,'cold start failed'); END`)
	opts := parentTestOptions(t, "fake", io.Discard, io.Discard)
	calls := 0
	var generation int64
	opts.launch = func(_ string, args []string, launch parentOptions, _ *childStderr) (int, error) {
		calls++
		a, err := parseArguments(args, dir)
		if err != nil {
			t.Fatal(err)
		}
		if calls < 3 && a.coldStart != os.Getpid() {
			t.Fatal("lost unfinished cold start", calls, a)
		}
		if calls == 1 {
			code, err := coldChildControl(ctx, dir, a, launch)
			if err == nil {
				t.Fatal("cold initialization failure missing", code, err)
			}
			projectionSQL(t, dir, `DROP TRIGGER fail_cold`)
			return code, err
		}
		if calls == 2 {
			if code, err := coldChildControl(ctx, dir, a, launch); code != 0 || err != nil {
				t.Fatal(code, err)
			}
			control, err := s.ExecutionControl(ctx)
			if err != nil {
				t.Fatal(err)
			}
			generation = control.Generation
			if _, err = s.SelectExecution(ctx, store.ExecutionRequest{Action: "start", Scope: "project", ExpectedGeneration: generation}); err != nil {
				t.Fatal(err)
			}
			return 1, errors.New("child ended after initialization")
		}
		if calls > 3 || a.coldStart != 0 {
			t.Fatal("cold start repeated", calls, a)
		}
		control, err := s.ExecutionControl(ctx)
		if err != nil || control.Generation != generation+1 {
			t.Fatal(control, err)
		}
		return 0, nil
	}
	if code, err := runParent(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts); code != 0 || err != nil || calls != 3 {
		t.Fatal(code, err, calls)
	}
}

func parentIndependentWriters(t *testing.T) {
	testHome(t)
	dir := t.TempDir()
	state := parentState{PID: os.Getpid(), Restarts: 3}
	if err := writeParentState(state); err != nil {
		t.Fatal(err)
	}
	if err := writeChildState(dir, map[string]json.RawMessage{"cold_done": json.RawMessage("123"), "binary_revision": json.RawMessage(`"child"`)}); err != nil {
		t.Fatal(err)
	}
	if got := savedParent(t, dir); !reflect.DeepEqual(got, state) {
		t.Fatal(got)
	}
	state.Restarts++
	if err := writeParentState(state); err != nil {
		t.Fatal(err)
	}
	child, err := readRunState(dir)
	if err != nil || string(child["binary_revision"]) != `"child"` || len(child["parent"]) != 0 {
		t.Fatal(child, err)
	}
}
