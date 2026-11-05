package main

import (
	"bytes"
	"context"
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
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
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
		name, candidate, stopReason string
		codes                       []int
		actions                     []string
		finalCode                   int
	}{
		{name: "normal", codes: []int{0}, actions: []string{"stop"}, stopReason: "exit"},
		{name: "configuration", codes: []int{2}, actions: []string{"config"}, finalCode: 2},
		{name: "install", candidate: strings.Repeat("a", 40), codes: []int{3, 0}, actions: []string{"replace", "stop"}},
		{name: "no candidate", codes: []int{3, 0}, actions: []string{"restart", "stop"}},
		{name: "error", codes: []int{1, 0}, actions: []string{"retry", "stop"}},
		{name: "stop file", codes: []int{3}, actions: []string{"stop"}, stopReason: "user"},
		{name: "busy port", codes: []int{1}, actions: []string{"stop"}, stopReason: "port", finalCode: 1},
		{name: "install rejected", candidate: "invalid", codes: []int{3, 0}, actions: []string{"restart", "stop"}},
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
				if calls == 0 && tc.candidate != "" {
					writeTestFile(t, opts.binary+".new", tc.candidate)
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

func caseExternalInstalledRevision(t *testing.T) {
	t.Run("constructor path binding", func(t *testing.T) {
		testHome(t)
		fixed := filepath.Join(t.TempDir(), "theora.exe")
		writeTestFile(t, fixed, "startup binary")
		uiHead := strings.Repeat("a", 40)
		ctx := contractContext(t)
		c := newConsoleControlAt(ctx, t.TempDir(), "", newConsoleSignals(ctx), fixed, uiHead, nil)
		queried, err := binaryEntry()
		designOK(t, err)
		if sameProjectPath(fixed, queried) {
			t.Fatal("fixture must distinguish startup identity from a later executable lookup")
		}
		for _, tc := range []struct {
			path string
			want bool
		}{{fixed, true}, {queried, false}} {
			designOK(t, writeParentState(parentState{Binary: tc.path, Installed: strings.Repeat("b", 40)}))
			row, err := c.engineState(contractContext(t), c.home)
			designOK(t, err)
			if row["ui_revision"] != uiHead || row["next_ready"] != tc.want {
				t.Fatal("constructor did not retain startup identity", row, fixed, queried, tc.path, tc.want)
			}
		}
	})
	binary, err := binaryEntry()
	designOK(t, err)
	other := filepath.Join(t.TempDir(), "theora.exe")
	writeTestFile(t, other, "different binary")
	for _, tc := range []struct {
		name, binary, source, installed string
		want                            bool
	}{
		{"no source changed", binary, "", "installed-head", true},
		{"no source same", binary, "", "ui-head", false},
		{"other path without source", other, "", "installed-head", false},
		{"other path with source", other, t.TempDir(), "installed-head", false},
		{"missing parent path", "", "", "installed-head", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			metadata := func(context.Context, string, ...string) ([]byte, error) {
				t.Fatal("path mismatch or sourceless readiness must not query git")
				return nil, nil
			}
			parent := parentState{Binary: tc.binary, Installed: tc.installed}
			if got := consoleNextReady(contractContext(t), tc.source, "ui-head", binary, parent, metadata); got != tc.want {
				t.Fatal("readiness", got, tc.want)
			}
		})
	}
	t.Run("parent symlink", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "theora.exe")
		if err := os.Symlink(binary, link); err != nil {
			t.Skip("OS does not permit symlink creation:", err)
		}
		if !consoleNextReady(contractContext(t), "", "ui-head", binary, parentState{Binary: link, Installed: "installed-head"}, nil) {
			t.Fatal("same physical binary was not ready")
		}
	})
}

func caseExternalColdCandidate(t *testing.T) {
	for _, source := range []bool{false, true} {
		t.Run(fmt.Sprintf("source=%t", source), func(t *testing.T) {
			checkExternalColdCandidate(t, source)
		})
	}
}

func checkExternalColdCandidate(t *testing.T, source bool) {
	base, model := newHostFixture(t)
	close(model.exit)
	entries := []projectEntry{hostEntry(t, "source"), hostEntry(t, "other")}
	ctx := contractContext(t)
	for _, entry := range entries {
		seedColdCandidateProject(t, entry)
	}
	hostRegistry(t, entries...)
	opts := parentTestOptions(t, "theora.exe", io.Discard, io.Discard)
	head := strings.Repeat("a", 40)
	writeTestFile(t, opts.binary+".new", head)
	calls := 0
	var generations []int64
	opts.launch = func(binary string, args []string, launch parentOptions, _ *childStderr) (int, error) {
		calls++
		a, err := parseArguments(args, entries[0].Path)
		designOK(t, err)
		installed, err := opts.revision(ctx, binary)
		designOK(t, err)
		if state := savedParent(t, entries[0].Path); state.Binary != binary || state.Installed != installed {
			t.Fatal("parent did not publish launch identity", state)
		}
		if calls == 2 && (installed != head || a.coldStart != 0) {
			t.Fatal("candidate launch reset cold identity", installed, a)
		}
		h := coldCandidateHost(t, base, a, opts, installed, source)
		if calls == 1 {
			code, err := runChild(ctx, entries[0].Path, h.Run(ctx))
			if code != 3 || err != nil {
				t.Fatal("first cold child did not request candidate installation", code, err)
			}
			generations = checkColdCandidateSelection(t, entries, nil)
			return code, err
		}
		childCtx, cancel := context.WithCancel(ctx)
		designOK(t, h.refresh(childCtx))
		checkColdCandidateSelection(t, entries, generations)
		cancel()
		if err := h.shutdown(context.Canceled); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		return 0, nil
	}
	code, err := runParent(ctx, config.Default(entries[0].Path, ""), []string{"run", "--child"}, opts)
	if code != 0 || err != nil || calls != 2 || savedParent(t, entries[0].Path).Installed != head {
		t.Fatal(code, err, calls, savedParent(t, entries[0].Path))
	}
	root, err := engineRoot()
	designOK(t, err)
	var state map[string]any
	designOK(t, json.Unmarshal([]byte(readFileString(t, filepath.Join(root, ".theora", "data", "parent.state"))), &state))
	if state["binary"] != opts.binary {
		t.Fatal("missing literal binary field", state)
	}
}

func coldCandidateHost(t *testing.T, base *engineHost, a arguments, opts parentOptions, installed string, source bool) *engineHost {
	h, err := newEngineHost(quietLogger())
	designOK(t, err)
	h.binary, h.coldStart = opts.binary, a.coldStart
	h.binaryRevision = opts.revision
	h.revision = func() string { return installed }
	h.build = func(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
		deps, close, err := base.build(ctx, cfg, logger)
		deps.Git = hostSourceGit{hostGit: hostGit{chatWriteGit: chatWriteGit{dir: cfg.Project.Path}}, present: source && filepath.Base(cfg.Project.Path) == "source"}
		deps.Revision = func() string { return "" }
		return deps, close, err
	}
	return h
}

func seedColdCandidateProject(t *testing.T, entry projectEntry) {
	s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer s.Close()
	seedTask(t, s)
	control, err := s.SelectExecution(contractContext(t), store.ExecutionRequest{Action: "start", Scope: "project"})
	designOK(t, err)
	_, err = s.SetExecutionAutoStart(contractContext(t), true, control)
	designOK(t, err)
}

func checkColdCandidateSelection(t *testing.T, entries []projectEntry, generations []int64) []int64 {
	var got []int64
	for i, entry := range entries {
		s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
		designOK(t, err)
		defer s.Close()
		control, err := s.ExecutionControl(contractContext(t))
		designOK(t, err)
		if control.AutoStart {
			t.Fatal("cold start left automatic execution enabled", control)
		}
		if generations != nil && control.Generation != generations[i] {
			t.Fatal("automatic child reset execution generation", control.Generation, generations[i])
		}
		got = append(got, control.Generation)
		tasks, err := s.ConsoleTasks(contractContext(t), "")
		designOK(t, err)
		for _, task := range tasks {
			state, err := s.TaskExecution(contractContext(t), graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
			designOK(t, err)
			if state.Selected {
				t.Fatal("unexpected selected task", entry.Name, task, state)
			}
		}
	}
	return got
}
