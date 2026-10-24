package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestParentSupervise(t *testing.T) {
	t.Run("internal-cold-arguments", func(t *testing.T) {
		for _, args := range [][]string{{"run", "--cold-start", "1"}, {"run", "--child", "--cold-start", "0"}} {
			if _, err := parseArguments(args, t.TempDir()); err == nil {
				t.Fatalf("accepted %v", args)
			}
		}
	})
	t.Run("process-only", parentProcessOnly)
	t.Run("cold-child-retry", parentColdChildRetry)
	t.Run("failures-and-steady", parentFailuresAndSteady)
	t.Run("independent-writers", parentIndependentWriters)
	t.Run("unsupported-child", parentUnsupportedChild)
	t.Run("replacement-goal", caseReplacementStartup)
	t.Run("non-build-child", func(t *testing.T) {
		dir, s := executionTestProject(t)
		if err := writeParentState(dir, parentState{ReplaceFailed: &parentReplaceFailed{Revision: strings.Repeat("a", 40)}}); err != nil {
			t.Fatal(err)
		}
		if err := childStartupGoal(contractContext(t), dir, "other-source", readStub{exists: false}); err != nil {
			t.Fatal(err)
		}
		goals, err := s.Goals(contractContext(t))
		if err != nil || len(goals) != 0 {
			t.Fatal(goals, err)
		}
	})
}

func parentProcessOnly(t *testing.T) {
	dir := t.TempDir()
	// A Store open on this path must fail, even if no query is made.
	if err := os.MkdirAll(filepath.Join(dir, ".theora", "data", "core.sqlite3"), 0700); err != nil {
		t.Fatal(err)
	}
	opts := parentTestOptions("fake", io.Discard, io.Discard)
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
	dir, s := executionTestProject(t)
	ctx := contractContext(t)
	seedTask(t, s)
	projectionSQL(t, dir, `CREATE TRIGGER fail_cold BEFORE UPDATE ON run_control BEGIN SELECT RAISE(ABORT,'cold start failed'); END`)
	opts := parentTestOptions("fake", io.Discard, io.Discard)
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

func parentFailuresAndSteady(t *testing.T) {
	dir := t.TempDir()
	ctx := contractContext(t)
	opts := parentTestOptions("fake", io.Discard, io.Discard)
	calls := 0
	opts.launch = func(_ string, _ []string, launch parentOptions, tail *childStderr) (int, error) {
		calls++
		if calls < 5 {
			fmt.Fprintln(tail, "panic: child")
			return 1, errors.New("child stopped")
		}
		before := savedParent(t, dir)
		if before.RestartFailing == nil || before.RestartFailing.Count != 4 || before.RestartFailing.Exit != 1 {
			t.Fatal(before)
		}
		opts.clock.(*parentClock).at = opts.clock.Now().Add(11 * time.Second)
		if err := launch.steady(); err != nil {
			t.Fatal(err)
		}
		after := savedParent(t, dir)
		if after.RestartFailing != nil || after.RestartSteady == "" {
			t.Fatal(after)
		}
		return 0, nil
	}
	if code, err := superviseChildren(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts); code != 0 || err != nil || calls != 5 {
		t.Fatal(code, err, calls)
	}
	if got := opts.clock.(*parentClock).waits; !reflect.DeepEqual(got, []time.Duration{10 * time.Second, 10 * time.Second, 10 * time.Second, 10 * time.Second}) {
		t.Fatal(got)
	}
}

func parentIndependentWriters(t *testing.T) {
	dir := t.TempDir()
	state := parentState{PID: os.Getpid(), Protocol: 1, Restarts: 3}
	if err := writeParentState(dir, state); err != nil {
		t.Fatal(err)
	}
	if err := writeChildState(dir, map[string]json.RawMessage{"cold_done": json.RawMessage("123"), "binary_revision": json.RawMessage(`"child"`)}); err != nil {
		t.Fatal(err)
	}
	if got := savedParent(t, dir); !reflect.DeepEqual(got, state) {
		t.Fatal(got)
	}
	state.Restarts++
	if err := writeParentState(dir, state); err != nil {
		t.Fatal(err)
	}
	child, err := readRunState(dir)
	if err != nil || string(child["binary_revision"]) != `"child"` || len(child["parent"]) != 0 {
		t.Fatal(child, err)
	}
}

func parentUnsupportedChild(t *testing.T) {
	for _, tc := range []struct {
		name               string
		protocol, contract int
	}{{"protocol", 0, 1}, {"database", 1, 2}} {
		t.Run(tc.name, func(t *testing.T) {
			dir, s := executionTestProject(t)
			ctx := contractContext(t)
			if tc.contract > 1 {
				projectionSQL(t, dir, `PRAGMA ignore_check_constraints=ON; UPDATE run_control SET execution_contract=2 WHERE id=1`)
			} else {
				setEndpointContract(t, dir, tc.contract)
			}
			calls := 0
			next := runtimePath(dir, "candidate.exe")
			writeTestFile(t, next, "binary")
			writeTestFile(t, next+".revision", strings.Repeat("a", 40)+"\n")
			opts := parentTestOptions("old", io.Discard, io.Discard)
			opts.skipSupport = func(context.Context, string) error { return nil }
			opts.launch = func(_ string, _ []string, _ parentOptions, _ *childStderr) (int, error) {
				calls++
				if calls == 1 {
					return runChild(ctx, dir, &engine.ErrRestartInto{Binary: next})
				}
				if err := writeParentState(dir, parentState{PID: os.Getpid(), ExecutionContract: 1, Protocol: tc.protocol}); err != nil {
					t.Fatal(err)
				}
				return startRun(ctx, config.Default(dir, ""), arguments{child: true}, io.Discard, io.Discard, opts.logger, nil)
			}
			code, err := superviseChildren(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts)
			if code != 0 || err != nil || calls != 2 || savedParent(t, dir).ReplaceFailed != nil {
				t.Fatal(code, err, calls)
			}
			state, err := readRunState(dir)
			if err != nil || string(state["parent_restart_required"]) != "true" {
				t.Fatal(state, err)
			}
			goals, err := s.Goals(ctx)
			if err != nil || len(goals) != 0 {
				t.Fatal(goals, err)
			}
			row, err := consoleEngine(ctx, dir)
			if err != nil {
				t.Fatal(err)
			}
			row["state"] = "stopped"
			if notice := consoleStopNotice(row); notice == nil || notice["title"] != "엔진을 다시 켜야 합니다" {
				t.Fatal(notice)
			}
		})
	}
}

func registerChildFailure(t *testing.T, ctx context.Context, dir string, opts parentOptions) {
	parent := savedParent(t, dir)
	if parent.ReplaceFailed == nil || !strings.HasPrefix(parent.ReplaceFailed.Revision, "aaaa") {
		t.Fatal(parent)
	}
	err := childStartupGoal(ctx, dir, "running-build-engine", readStub{exists: true})
	if err != nil {
		opts.logger.Warn("register replacement startup Goal", "error", err)
	}
}
