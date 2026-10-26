package main

import (
	"bytes"
	"context"
	"encoding/hex"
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
	t.Run("failures-and-steady", parentFailuresAndSteady)
	t.Run("independent-writers", parentIndependentWriters)
	t.Run("unsupported-child", parentUnsupportedChild)
	t.Run("exit-interpretation-log", parentExitLog)
	t.Run("replacement-goal", caseReplacementStartup)
	t.Run("non-build-child", func(t *testing.T) {
		dir, s := executionTestProject(t)
		if err := writeParentState(parentState{ReplaceFailed: &parentReplaceFailed{Revision: strings.Repeat("a", 40)}}); err != nil {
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
		{name: "early new child failure", candidate: strings.Repeat("a", 40), codes: []int{3, 1, 0}, actions: []string{"replace", "rollback", "stop"}},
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

func parentFailuresAndSteady(t *testing.T) {
	testHome(t)
	dir := t.TempDir()
	ctx := contractContext(t)
	opts := parentTestOptions(t, "fake", io.Discard, io.Discard)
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
	testHome(t)
	dir := t.TempDir()
	state := parentState{PID: os.Getpid(), Protocol: 1, Restarts: 3}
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

func parentUnsupportedChild(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		name     string
		protocol int
	}{{"first parent protocol", 1}, {"project parent protocol", 2}} {
		t.Run(tc.name, func(t *testing.T) {
			dir, s := executionTestProject(t)
			ctx := contractContext(t)
			setEndpointContract(t, dir, 1)
			calls := 0

			opts := parentTestOptions(t, "old", io.Discard, io.Discard)
			writeTestFile(t, opts.binary+".new", strings.Repeat("a", 40))
			opts.launch = func(binary string, _ []string, _ parentOptions, _ *childStderr) (int, error) {
				calls++
				if calls == 2 && tc.protocol == 1 && binary != runtimePath(dir, "theora-aaaaaaaaaaaa.exe") {
					t.Fatal("base parent did not launch the admitted candidate", binary)
				}
				if calls == 1 {
					return runChild(ctx, dir, &engine.ErrRestartInto{})
				}
				if err := writeParentState(parentState{PID: os.Getpid(), ExecutionContract: 1, Protocol: tc.protocol}); err != nil {
					t.Fatal(err)
				}
				return startRun(ctx, arguments{child: true, project: dir}, io.Discard, io.Discard, opts.logger)
			}
			var code int
			var err error
			if tc.protocol == 1 {
				code, err = parentFirstProtocol(t, ctx, dir, opts)
			} else {
				code, err = superviseChildren(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts)
			}
			if code != 0 || err != nil || calls != 2 || savedParent(t, dir).ReplaceFailed != nil {
				t.Fatal(code, err, calls)
			}
			state, err := readEngineState()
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

// Protocol 1 admits a candidate through its sidecar and skip probe before the child can request a parent restart.
func parentFirstProtocol(t *testing.T, ctx context.Context, dir string, opts parentOptions) (int, error) {
	head := strings.Repeat("a", 40)
	candidate := runtimePath(dir, "theora-"+head[:12]+".exe")
	writeTestFile(t, candidate, "candidate image")
	info, err := os.Stat(candidate)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, candidate+".revision", fmt.Sprintf("%s\n%d %d\n", head, info.Size(), info.ModTime().UnixNano()))
	tail := &childStderr{out: io.Discard}
	code, err := opts.launch(opts.binary, []string{"run", "--child"}, opts, tail)
	if code != 3 || err != nil {
		t.Fatal(code, err)
	}
	data, err := os.ReadFile(candidate + ".revision")
	if err != nil {
		t.Fatal(err)
	}
	revision, _, _ := strings.Cut(string(data), "\n")
	revision = strings.TrimSuffix(revision, "\r")
	if len(revision) != 40 && len(revision) != 64 {
		t.Fatal("base parent requires a full commit id", revision)
	}
	if _, err := hex.DecodeString(revision); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	code = execute(ctx, []string{"__rebuild-skip"}, dir, &out, &stderr, "")
	if code != 0 || strings.TrimSpace(out.String()) != "1" || stderr.Len() != 0 {
		t.Fatal("base parent rejected skip support", code, out.String(), stderr.String())
	}
	code, err = opts.launch(candidate, []string{"run", "--child"}, opts, tail)
	exit, cause, reason := parentExit(ctx, dir, code, tail.data, err)
	if code != 0 || cause != nil || reason != "exit" {
		t.Fatal("base parent must stop without returning to its prior binary", code, err, exit, cause, reason)
	}
	return exit, cause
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
		for _, fail := range []bool{false, true} {
			t.Run(fmt.Sprintf("source=%t fail=%t", source, fail), func(t *testing.T) {
				checkExternalColdCandidate(t, source, fail)
			})
		}
	}
}

func checkExternalColdCandidate(t *testing.T, source, fail bool) {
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
		if calls == 2 {
			if installed != head || a.coldStart != 0 {
				t.Fatal("candidate launch reset cold identity", installed, a)
			}
			if fail {
				return 1, errors.New("candidate startup failed")
			}
		}
		h := coldCandidateHost(t, base, a, opts, installed, source)
		if calls == 1 {
			code, err := runChild(ctx, entries[0].Path, h.Run(ctx))
			if code != 3 || err != nil {
				t.Fatal("first cold child did not request candidate installation", code, err)
			}
			generations = checkColdCandidateSelection(t, entries, nil, "")
			return code, err
		}
		childCtx, cancel := context.WithCancel(ctx)
		designOK(t, h.refresh(childCtx))
		h.startupGoal(childCtx)
		selected := ""
		if fail && source {
			selected = "replace-" + head[:12]
		}
		checkColdCandidateSelection(t, entries, generations, selected)
		cancel()
		if err := h.shutdown(context.Canceled); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		return 0, nil
	}
	code, err := runParent(ctx, config.Default(entries[0].Path, ""), []string{"run", "--child"}, opts)
	wantCalls, wantRevision := 2, head
	if fail {
		wantCalls, wantRevision = 3, strings.Repeat("0", 40)
	}
	if code != 0 || err != nil || calls != wantCalls || savedParent(t, entries[0].Path).Installed != wantRevision {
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

func caseRejectedCandidateSkip(t *testing.T) {
	testHome(t)
	t.Setenv("THEORA_REBUILD_SKIP", "inherited-must-not-leak")
	ctx := contractContext(t)
	dir := t.TempDir()
	var logs bytes.Buffer
	opts := parentTestOptions(t, "theora.exe", io.Discard, &logs)
	prior := strings.Repeat("0", 40)
	rejected, next := strings.Repeat("a", 40), strings.Repeat("b", 40)
	blocked := opts.binary + ".old-" + prior[:12]
	writeTestFile(t, filepath.Join(blocked, "occupied"), "blocks installation rename")
	writeTestFile(t, opts.binary+".new", rejected)
	calls := 0
	opts.launch = func(binary string, _ []string, launch parentOptions, _ *childStderr) (int, error) {
		calls++
		if binary != opts.binary || calls > 3 {
			t.Fatal("unexpected launch", binary, calls)
		}
		wantSkip := ""
		if calls == 2 {
			wantSkip = rejected
		}
		checkChildLaunchEnv(t, launch.childEnv, wantSkip)
		wantInstalled := prior
		if calls == 3 {
			wantInstalled = next
		}
		if readFileString(t, binary) != wantInstalled || savedParent(t, dir).Installed != wantInstalled {
			t.Fatal("wrong installed binary", calls, savedParent(t, dir))
		}
		if calls == 2 {
			if readFileString(t, binary+".new") != rejected || !strings.Contains(logs.String(), "replacement not accepted") {
				t.Fatal("rejected candidate was lost or rejection was not reported", logs.String())
			}
			designOK(t, launch.steady())
			designOK(t, os.RemoveAll(blocked))
			writeTestFile(t, binary+".new", next)
		}
		if calls == 3 {
			if _, err := os.Stat(binary + ".new"); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("successful installation left candidate", err)
			}
			return 0, nil
		}
		return 3, nil
	}
	code, err := superviseChildren(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts)
	if code != 0 || err != nil || calls != 3 {
		t.Fatal(code, err, calls, logs.String())
	}
}

func coldCandidateHost(t *testing.T, base *engineHost, a arguments, opts parentOptions, installed string, source bool) *engineHost {
	h, err := newEngineHost(quietLogger())
	designOK(t, err)
	h.binary, h.coldStart = opts.binary, a.coldStart
	h.binaryRevision = opts.revision
	h.revision = func() string { return installed }
	h.checkUI = func(context.Context) error { return nil }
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
	_, err = s.SetRunControl(contractContext(t), store.RunControl{Mode: store.ControlStopped}, nil)
	designOK(t, err)
	setEndpointContract(t, entry.Path, 1)
	seedTask(t, s)
	control, err := s.SelectExecution(contractContext(t), store.ExecutionRequest{Action: "start", Scope: "project"})
	designOK(t, err)
	_, err = s.SetExecutionAutoStart(contractContext(t), true, control)
	designOK(t, err)
}

func checkColdCandidateSelection(t *testing.T, entries []projectEntry, generations []int64, selected string) []int64 {
	var got []int64
	for i, entry := range entries {
		s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
		designOK(t, err)
		defer s.Close()
		control, err := s.ExecutionControl(contractContext(t))
		designOK(t, err)
		if control.AutoStart || control.Contract != 1 {
			t.Fatal("cold start left automatic execution enabled", control)
		}
		if generations != nil && control.Generation != generations[i]+int64(boolCount(i == 0 && selected != "")) {
			t.Fatal("automatic child reset execution generation", control.Generation, generations[i])
		}
		got = append(got, control.Generation)
		tasks, err := s.ConsoleTasks(contractContext(t), true)
		designOK(t, err)
		for _, task := range tasks {
			state, err := s.TaskExecution(contractContext(t), graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
			designOK(t, err)
			want := i == 0 && selected != "" && task.GoalID == selected
			if state.Selected != want {
				t.Fatal("unexpected selected task", entry.Name, task, state)
			}
		}
		if i == 0 && selected != "" {
			if _, err := s.Goal(contractContext(t), selected); err != nil {
				t.Fatal("startup correction Goal missing", err)
			}
		}
	}
	return got
}
