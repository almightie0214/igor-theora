package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func parentContractEvidence(t *testing.T) func(string, ...any) {
	path := filepath.Join("..", "..", ".theora", "evidence", "parent-contract", t.Name()+".txt")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(file, "%s; %s/%s %s; temporary projects; injected launches or fixture executables; no external provider; no fixed ports\n", t.Name(), runtime.GOOS, runtime.GOARCH, runtime.Version())
	t.Cleanup(func() {
		fmt.Fprintf(file, "failed=%t\n", t.Failed())
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	return func(format string, args ...any) { t.Logf(format, args...); fmt.Fprintf(file, format+"\n", args...) }
}

// Exercise parent startup through real Engine.Reset/admission, not just the
// selected bits: interrupted comparisons have a separate running/drain path.
func TestExecutionColdStartComparison(t *testing.T) {
	for _, mode := range []string{"manual", "manual-open", "replacement", "drain"} {
		t.Run(mode, func(t *testing.T) {
			log := parentContractEvidence(t)
			cfg, deps, ref, requests := coldComparison(t)
			cancel, done := startComparisonChild(t, deps)
			prior := awaitComparisonRequest(t, requests, done)
			stopComparisonChild(t, cancel, done)
			before := interruptedComparison(t, deps.Store, ref)
			if mode == "manual-open" {
				before = openColdComparison(t, deps.Store, ref, before)
				log("crash fixture: implement run=%d remains running with empty result; note contains continued_from=%d and output_only=true", before[2].ID, before[1].ID)
			}
			if mode == "drain" {
				if _, err := deps.Store.SetGoalStopped(context.Background(), ref.GoalID, true); err != nil {
					t.Fatal(err)
				}
			}
			opts := parentTestOptions("fixture", io.Discard, io.Discard)
			opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
				if strings.HasPrefix(mode, "manual") {
					checkColdComparisonWaiting(t, deps, ref, before, requests)
					if _, err := deps.Store.SetGoalStopped(context.Background(), ref.GoalID, false); err != nil {
						t.Fatal(err)
					}
				}
				cancel, done := startComparisonChild(t, deps)
				next := awaitComparisonRequest(t, requests, done)
				stopComparisonChild(t, cancel, done)
				checkComparisonContinuation(t, deps, ref, before, prior, next)
				return 0, nil
			}
			var code int
			var err error
			if strings.HasPrefix(mode, "manual") {
				code, err = runParent(context.Background(), cfg, []string{"run", "--child"}, opts)
			} else {
				// A replacement remains under the same parent and must not reset
				// execution intent or turn a comparison stop into a hard pause.
				code, err = superviseChildren(context.Background(), cfg, []string{"run", "--child"}, opts)
			}
			if code != 0 || err != nil {
				t.Fatal(code, err)
			}
			if strings.HasPrefix(mode, "manual") {
				log("%s: real engine startup closed open runs as interrupted with provenance intact; cold start and ordinary project start admitted no comparison job; comparison-only start continued attempt=1, original worktree/history, continued_from=%d", mode, before[len(before)-1].ID)
			} else {
				log("%s: replacement child continued the interrupted running arm with attempt=1, original worktree/history, continued_from=%d", mode, before[1].ID)
			}
		})
	}
}

func interruptedComparison(t *testing.T, s *store.Store, ref graph.TaskRef) []store.Run {
	before, err := s.Runs(context.Background(), ref, nil)
	if err != nil || len(before) != 2 || before[0].Stage != "prepare" || before[1].Stage != "implement" || before[1].Failure != graph.Interrupted {
		t.Fatalf("missing interrupted attempt: %+v %v", before, err)
	}
	task, err := s.Task(context.Background(), ref)
	if err != nil || task.Status != graph.Running || task.Attempt != 1 {
		t.Fatal("fixture is not a running comparison", task, err)
	}
	return before
}

// Seed process death during a continued provider request, before FinishRun.
// Use the real engine's consumed events and worktree for a restorable attempt;
// the new continuation and its provenance are durable but still open.
func openColdComparison(t *testing.T, s *store.Store, ref graph.TaskRef, before []store.Run) []store.Run {
	ctx := context.Background()
	prior := before[len(before)-1]
	id, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: prior.Attempt, Round: prior.Round,
		Stage: "implement", Worktree: prior.Worktree, BaseCommit: prior.BaseCommit, StartedAt: prior.StartedAt})
	if err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, prior.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if err := s.AppendEvent(ctx, id, event.Kind, event.Payload, event.At); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AppendEvent(ctx, id, "note", fmt.Sprintf(`{"continued_from":%d,"output_only":true}`, prior.ID), prior.FinishedAt); err != nil {
		t.Fatal(err)
	}
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil || len(runs) != len(before)+1 {
		t.Fatal("open comparison fixture", runs, err)
	}
	opened := runs[len(runs)-1]
	if opened.ID != id || opened.Status != "running" || opened.Result != "" || opened.Failure != "" || !opened.FinishedAt.IsZero() {
		t.Fatal("fixture is already closed", opened)
	}
	return runs
}

func coldComparison(t *testing.T) (config.Config, engine.Deps, graph.TaskRef, <-chan codex.Request) {
	dir, s := executionTestProject(t)
	gitTest(t, dir, "init", "-b", "main")
	gitTest(t, dir, "config", "user.name", "Test")
	gitTest(t, dir, "config", "user.email", "test@local")
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n")
	writeTestFile(t, filepath.Join(dir, "theora.gate.json"), `{"commands":[["go","version"]]}`)
	gitTest(t, dir, "add", ".gitignore", "theora.gate.json")
	gitTest(t, dir, "commit", "-m", "Comparison fixture")
	repo, err := gitops.Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	base, err := repo.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	role := engine.Role{Provider: "codex", Model: "arm-a", ContextTokens: 166667}
	meta, err := json.Marshal(map[string]any{"source": "source/t", "pair": 1, "base": base, "arm": "a", "role": role})
	if err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "theora-compare-cold", ID: "a", Isolated: true}
	if err := s.AddGoal(context.Background(), graph.Goal{ID: ref.GoalID}, []graph.Task{{GoalID: ref.GoalID, ID: ref.ID, Title: "Comparison", Spec: "Write comparison.txt", Status: graph.ReadyStatus, Compare: string(meta)}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetGoalStopped(context.Background(), ref.GoalID, false); err != nil {
		t.Fatal(err)
	}
	requests := make(chan codex.Request, 4)
	first := true
	provider := tellScript(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		if first {
			first = false
			return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "function_call", CallID: "write", Name: "write_file", Arguments: `{"path":"comparison.txt","content":"kept\n"}`}}}, nil
		}
		req.Items = append([]codex.Item(nil), req.Items...)
		requests <- req
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	cfg := config.Default(dir, config.DefaultRoles(dir))
	deps := engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: provider, Clock: clock{},
		Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role},
		ProjectPath: dir, Branch: "main", RoleContractsDir: cfg.Project.RoleContracts,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Revision: func() string { return "" }}
	deps.Limits.TickInterval = 5 * time.Millisecond
	return cfg, deps, ref, requests
}

func startComparisonChild(t *testing.T, deps engine.Deps) (context.CancelFunc, <-chan error) {
	// Waits carry their own limits; a whole-life deadline cut long scenarios under gate load (T-519).
	ctx, cancel := context.WithCancel(context.Background())
	done, finished := make(chan error, 1), make(chan struct{})
	go func() { defer close(finished); done <- engine.New(deps).Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-finished:
		case <-time.After(10 * time.Second):
			t.Error("comparison engine did not finish cleanup")
		}
	})
	return cancel, done
}

func stopComparisonChild(t *testing.T, cancel context.CancelFunc, done <-chan error) {
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("comparison child shutdown", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("comparison child did not stop")
	}
}

func awaitComparisonRequest(t *testing.T, requests <-chan codex.Request, done <-chan error) codex.Request {
	select {
	case req := <-requests:
		return req
	case err := <-done:
		t.Fatal("comparison child exited before the fixture provider", err)
	case <-time.After(10 * time.Second):
		t.Fatal("comparison child did not reach the fixture provider")
	}
	return codex.Request{}
}

func checkColdComparisonWaiting(t *testing.T, deps engine.Deps, ref graph.TaskRef, before []store.Run, requests <-chan codex.Request) {
	ctx := context.Background()
	ticks := make(chan struct{}, 4)
	deps.AfterTick = func() {
		select {
		case ticks <- struct{}{}:
		default:
		}
	}
	cancel, done := startComparisonChild(t, deps)
	for n := 0; n < 3; n++ {
		awaitSignal(t, ticks)
	}
	before = checkColdComparisonRuns(t, deps.Store, ref, before)
	stopComparisonChild(t, cancel, done)
	checkComparisonHeld(t, deps.Store, ref, before, requests)
	control, err := deps.Store.ExecutionControl(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Ordinary project start is not an explicit comparison start.
	if _, err := deps.Store.SelectExecution(ctx, store.ExecutionRequest{Scope: "project", Action: "start", ExpectedGeneration: control.Generation}); err != nil {
		t.Fatal(err)
	}
	// A fresh child and tick channel rule out consuming pre-command ticks.
	ticks = make(chan struct{}, 4)
	cancel, done = startComparisonChild(t, deps)
	for n := 0; n < 3; n++ {
		awaitSignal(t, ticks)
	}
	stopComparisonChild(t, cancel, done)
	checkComparisonHeld(t, deps.Store, ref, before, requests)
}

func checkColdComparisonRuns(t *testing.T, s *store.Store, ref graph.TaskRef, before []store.Run) []store.Run {
	after, err := s.Runs(context.Background(), ref, nil)
	if err != nil || len(after) != len(before) {
		t.Fatal("cold startup opened a new job", after, err)
	}
	for i, want := range before {
		if want.Status == "running" {
			closed := after[i]
			if closed.Status != "interrupted" || closed.Failure != graph.Interrupted || closed.FinishedAt.IsZero() {
				t.Fatal("cold startup left comparison run open", closed)
			}
			var result struct {
				ContinuedFrom int64 `json:"continued_from"`
				OutputOnly    bool  `json:"output_only"`
			}
			if err := json.Unmarshal([]byte(closed.Result), &result); err != nil || result.ContinuedFrom != before[i-1].ID || !result.OutputOnly {
				t.Fatal("cold startup lost run provenance", closed, err)
			}
			want.Status, want.Failure = "interrupted", graph.Interrupted
			want.FinishedAt, want.Result = closed.FinishedAt, closed.Result
		}
		if !reflect.DeepEqual(want, after[i]) {
			t.Fatal("cold startup changed retained run fields", want, after[i])
		}
	}
	return after
}

func checkComparisonHeld(t *testing.T, s *store.Store, ref graph.TaskRef, before []store.Run, requests <-chan codex.Request) {
	ctx := context.Background()
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.Paused || task.Attempt != 1 {
		t.Fatal("cold comparison was not held", task, err)
	}
	after, err := s.Runs(ctx, ref, nil)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("cold startup opened a job or changed prior runs", after, err)
	}
	select {
	case req := <-requests:
		t.Fatal("cold comparison called provider", req)
	default:
	}
}

func checkComparisonContinuation(t *testing.T, deps engine.Deps, ref graph.TaskRef, before []store.Run, prior, next codex.Request) {
	task, err := deps.Store.Task(context.Background(), ref)
	if err != nil || task.Status != graph.Running || task.Attempt != 1 {
		t.Fatal("comparison did not continue the same attempt", task, err)
	}
	runs, err := deps.Store.Runs(context.Background(), ref, nil)
	if err != nil || len(runs) != len(before)+1 {
		t.Fatal("comparison opened unexpected runs", runs, err)
	}
	last, prev := runs[len(runs)-1], before[len(before)-1]
	if last.Stage != "implement" || last.Attempt != 1 || last.Worktree != prev.Worktree {
		t.Fatal("comparison restarted instead of continuing", runs)
	}
	var result struct {
		ContinuedFrom int64 `json:"continued_from"`
	}
	if err := json.Unmarshal([]byte(last.Result), &result); err != nil || result.ContinuedFrom != prev.ID {
		t.Fatal("comparison lost continuation provenance", last, err)
	}
	checkComparisonHistory(t, last.Worktree, prior, next)
}

func checkComparisonHistory(t *testing.T, tree string, prior, next codex.Request) {
	data, err := os.ReadFile(filepath.Join(tree, "comparison.txt"))
	// Tool-output names are transport metadata, reconstructed by call ID from
	// persisted events. Check the actual consumed packet/call/output history.
	for i := range prior.Items {
		if prior.Items[i].Kind == "function_call_output" {
			prior.Items[i].Name = ""
		}
	}
	if err != nil || string(data) != "kept\n" || len(next.Items) <= len(prior.Items) || !reflect.DeepEqual(next.Items[:len(prior.Items)], prior.Items) {
		t.Fatalf("comparison lost worktree or consumed conversation: data=%q prior=%#v next=%#v err=%v", data, prior.Items, next.Items, err)
	}
}

func TestExecutionParentContract(t *testing.T) {
	log := parentContractEvidence(t)
	ctx := context.Background()
	dir, s := executionTestProject(t)
	setEndpointContract(t, dir, 0)
	seedTask(t, s)
	writeTestFile(t, runtimePath(dir, "next"), "child activation intent is not a manual start")
	old := parentState{PID: os.Getpid()}
	if err := writeParentState(dir, old); err != nil {
		t.Fatal(err)
	}
	// The old parent's replacement has no authority to reset or activate, even
	// when the replacement code itself understands the new contract.
	for i := 0; i < 2; i++ {
		if err := checkChildExecution(ctx, dir); err != nil {
			t.Fatal(err)
		}
		if code, err := runChild(ctx, dir, &engine.ErrRestartInto{Binary: runtimePath(dir, "new.exe")}); code != 3 || err != nil {
			t.Fatal(code, err)
		}
		control, err := s.ExecutionControl(ctx)
		if err != nil || control.Contract != 0 {
			t.Fatal(control, err)
		}
	}
	log("old parent automatic child replacements: contract=0")
	// Only a new parent activates: next and old child intent are not starts.
	opts := parentTestOptions("prepared", io.Discard, io.Discard)
	calls := 0
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
		calls++
		c, err := s.ExecutionControl(ctx)
		ctl, readErr := s.RunControl(ctx)
		if err != nil || readErr != nil || c.Contract != 1 || ctl.Mode != store.ControlStopped {
			t.Fatal(c, ctl, err, readErr)
		}
		return 0, nil
	}
	if code, err := runParent(ctx, config.Default(dir, ""), []string{"run", "--child"}, opts); code != 0 || err != nil || calls != 1 {
		t.Fatal(code, err, calls)
	}
	log("supported new parent cold start: contract=1, control=stopped, launches=%d, activation-ready=%t", calls, executionActivationReady)
	if !executionActivationReady {
		t.Fatal("complete preparation must enable cold-parent activation")
	}
	t.Run("supporting parent required for active contract", testExecutionSupportingParent)
}

func testExecutionSupportingParent(t *testing.T) {
	ctx := context.Background()
	dir, _ := executionTestProject(t)
	old := parentState{PID: os.Getpid()}
	opts := parentTestOptions("supporting", io.Discard, io.Discard)
	// An active DB is a test fixture, not an operational 0 -> 1 transition.
	if err := writeParentState(dir, old); err != nil {
		t.Fatal(err)
	}
	if err := checkChildExecution(ctx, dir); err == nil {
		t.Fatal("contract-1 child accepted an old parent")
	}
	cfg := config.Default(dir, "")
	code, err := startRun(ctx, cfg, arguments{child: true}, io.Discard, io.Discard, opts.logger, nil)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "requires a supported running parent") {
		t.Fatal("child startup bypassed parent check", code, err)
	}
	code, err = runCommand(ctx, cfg, arguments{child: true}, io.Discard, io.Discard, opts.logger)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "requires a supported running parent") {
		t.Fatal("child command bypassed parent check", code, err)
	}
	calls := 0
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
		calls++
		if err := checkChildExecution(ctx, dir); err != nil {
			t.Fatal(err)
		}
		return 0, nil
	}
	if code, err := runParent(ctx, config.Default(dir, ""), []string{"run"}, opts); code != 0 || err != nil || calls != 1 {
		t.Fatal(code, err, calls)
	}
	t.Log("contract-1 fixture: old parent refused; supporting cold parent admitted child")
}

func TestExecutionFallbackVersion(t *testing.T) {
	log := parentContractEvidence(t)
	for _, failure := range []string{"initial", "replacement", "fallback", "probe error"} {
		t.Run(failure, func(t *testing.T) {
			dir, _ := executionTestProject(t)
			first, next := runtimePath(dir, "first.exe"), runtimePath(dir, "next.exe")
			writeTestFile(t, next, "fake executable")
			writeTestFile(t, runtimePath(dir, "next"), next)
			opts := parentTestOptions(first, io.Discard, io.Discard)
			var launched, probed []string
			opts.support = func(_ context.Context, path string) (executionSupport, error) {
				probed = append(probed, path)
				if failure == "probe error" {
					return executionSupport{}, fmt.Errorf("unreadable support information")
				}
				child := 1
				if failure == "initial" || failure == "replacement" && path == next || failure == "fallback" && len(launched) == 2 {
					child = 0
				}
				return executionSupport{Parent: 1, Child: child}, nil
			}
			opts.launch = func(path string, _ []string, _ parentOptions, _ *childStderr) (int, error) {
				launched = append(launched, path)
				if len(launched) == 1 {
					return 3, nil
				}
				if len(launched) > 2 {
					t.Fatal("unsupported fallback launched", path)
				}
				return 1, fmt.Errorf("new child failed")
			}
			code, err := runParent(context.Background(), config.Default(dir, ""), []string{"run"}, opts)
			want := map[string]int{"initial": 0, "replacement": 1, "fallback": 2, "probe error": 0}[failure]
			if code != 1 || err == nil || len(launched) != want {
				t.Fatal(code, err, launched, probed)
			}
			log("%s: launched=%d, probes=%d, refused=%v", failure, len(launched), len(probed), err)
		})
	}
}

func TestExecutionColdStart(t *testing.T) {
	log := parentContractEvidence(t)
	for _, flags := range [][]string{nil, {"--start"}} {
		t.Run(fmt.Sprint(flags), func(t *testing.T) {
			dir, s := executionTestProject(t)
			ctx := context.Background()
			if err := s.AddGoal(ctx, graph.Goal{ID: "other", Title: "other", Spec: "other"}, []graph.Task{{GoalID: "other", ID: "t", Title: "other", Spec: "other", Status: graph.ReadyStatus, Touches: []string{"other"}}}, nil); err != nil {
				t.Fatal(err)
			}
			// Earlier registration is not part of an explicit Goal/Task start.
			seedTask(t, s)
			if _, err := s.SelectExecution(ctx, store.ExecutionRequest{Action: "start", Scope: "project"}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.SetExecutionAutoStart(ctx, true, 1); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, runtimePath(dir, "next"), "stale child intent")
			opts := parentTestOptions("supporting", io.Discard, io.Discard)
			calls := 0
			var firstGeneration int64
			opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
				calls++
				c, err := s.ExecutionControl(ctx)
				if err != nil || c.AutoStart || c.Contract != 1 || c.Generation < 3 {
					t.Fatal(c, err)
				}
				for _, goal := range []string{"g", "other"} {
					state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: goal, ID: "t"})
					want := len(flags) > 0 && (flags[0] == "--start" || goal == "g")
					if err != nil || state.Selected != want || state.FirstRequestOrder == 0 {
						t.Fatal(goal, state, want, err)
					}
				}
				if calls == 1 {
					firstGeneration = c.Generation
					return runChild(ctx, dir, &engine.ErrRestartInto{Binary: runtimePath(dir, "child.exe")})
				}
				if c.Generation != firstGeneration {
					t.Fatal("automatic replacement reset execution intent", firstGeneration, c.Generation)
				}
				return 0, nil
			}
			writeTestFile(t, runtimePath(dir, "child.exe"), "fake executable")
			code, err := runParent(ctx, config.Default(dir, ""), append([]string{"run"}, flags...), opts)
			if code != 0 || err != nil || calls != 2 {
				t.Fatal(code, err, calls)
			}
			log("manual flags=%v: scoped selection checked before both launches; automatic replacement retained selection", flags)
		})
	}
}

func TestExecutionBinarySupport(t *testing.T) {
	log := parentContractEvidence(t)
	dir, _ := executionTestProject(t)
	binary := runtimePath(dir, "theora.exe")
	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build actual CLI: %v\n%s", err, output)
	}
	support, err := readExecutionSupport(context.Background(), binary)
	if err != nil || support != (executionSupport{Parent: 1, Child: 1, Activate: true}) {
		t.Fatal(support, err)
	}
	var output bytes.Buffer
	if code := execute(context.Background(), []string{executionContractCommand}, dir, &output, io.Discard, ""); code != 0 {
		t.Fatal(code)
	}
	var decoded executionSupport
	if err := json.Unmarshal(output.Bytes(), &decoded); err != nil || !reflect.DeepEqual(decoded, support) {
		t.Fatal(decoded, support, err)
	}
	log("real executable capability probe: %s", strings.TrimSpace(output.String()))
}

func TestExecutionUnsupportedBinary(t *testing.T) {
	log := parentContractEvidence(t)
	dir, s := executionTestProject(t)
	ctx := context.Background()
	if _, err := s.SetExecutionAutoStart(ctx, true, 0); err != nil {
		t.Fatal(err)
	}
	path, binary := runtimePath(dir, "old.go"), runtimePath(dir, "old.exe")
	report, launched := runtimePath(dir, "support.json"), runtimePath(dir, "launched")
	writeTestFile(t, path, fmt.Sprintf(`package main
import("os")
func main(){if len(os.Args)==2 && os.Args[1]==%q { data,_:=os.ReadFile(%q);os.Stdout.Write(data);return };os.WriteFile(%q,[]byte("launched"),0600)}`, executionContractCommand, report, launched))
	if output, err := exec.Command("go", "build", "-o", binary, path).CombinedOutput(); err != nil {
		t.Fatalf("build old fixture: %v %s", err, output)
	}
	for _, data := range []string{`{"parent":1,"child":0,"activate":false}`, `{}`, `not JSON`} {
		writeTestFile(t, report, data)
		opts := parentTestOptions(binary, io.Discard, io.Discard)
		opts.support = nil // Exercise the actual executable query, not a fake answer.
		code, err := runParent(ctx, config.Default(dir, ""), []string{"run"}, opts)
		if code != 1 || err == nil {
			t.Fatal(code, err)
		}
		if _, err := os.Stat(launched); !os.IsNotExist(err) {
			t.Fatal("old binary executed work", err)
		}
		control, readErr := s.ExecutionControl(ctx)
		if readErr != nil || !control.AutoStart || control.Generation != 1 {
			t.Fatal("unsupported binary changed intent", control, readErr)
		}
		log("real binary report=%s: refused before work/reset: %v", data, err)
	}
}

func TestExecutionColdStartRejectsLiveChild(t *testing.T) {
	dir, s := executionTestProject(t)
	ctx := context.Background()
	if _, err := s.SetExecutionAutoStart(ctx, true, 0); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	opts := parentTestOptions("unused", io.Discard, io.Discard)
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) {
		t.Fatal("launched over a live child")
		return 0, nil
	}
	if code, err := runParent(ctx, config.Default(dir, ""), []string{"run"}, opts); code != 1 || err == nil {
		t.Fatal(code, err)
	}
	control, err := s.ExecutionControl(ctx)
	if err != nil || !control.AutoStart || control.Generation != 1 {
		t.Fatal("live execution intent changed", control, err)
	}
}

func TestExecutionActivation(t *testing.T) {
	t.Run("old-parent-and-cold-activation", TestExecutionParentContract)
	t.Run("manual-and-automatic-selection", TestExecutionColdStart)
	t.Run("comparison-only-control", TestExecutionColdStartComparison)
	t.Run("unsupported-child", TestExecutionUnsupportedBinary)
	t.Run("child-lock", TestExecutionColdStartRejectsLiveChild)
	t.Run("rollback-and-endpoints", testActivationRollback)
	t.Run("old-control-transition", TestExecutionControlTransition)
	t.Run("old-control-serial", TestExecutionControlSerial)
	t.Run("old-command-transition", TestExecutionCommandTransition)
	t.Run("old-goal-endpoint", TestExecutionGoalEndpoint)
	t.Run("shared-preparation-ui", TestExecutionParentUITransition)
}

func testActivationRollback(t *testing.T) {
	log := parentContractEvidence(t)
	ctx := context.Background()
	dir, s := executionTestProject(t)
	setEndpointContract(t, dir, 0)
	seedTask(t, s)
	projectionSQL(t, dir, `CREATE TRIGGER fail_activation BEFORE UPDATE OF auto_start ON run_control BEGIN SELECT RAISE(ABORT,'activation failure'); END`)
	opts := parentTestOptions("fixture", io.Discard, io.Discard)
	calls := 0
	opts.launch = func(string, []string, parentOptions, *childStderr) (int, error) { calls++; return 0, nil }
	code, err := runParent(ctx, config.Default(dir, ""), []string{"run"}, opts)
	c, readErr := s.ExecutionControl(ctx)
	backups, globErr := filepath.Glob(filepath.Join(dir, ".theora", "backups", "*.sqlite3"))
	if code != 1 || err == nil || readErr != nil || globErr != nil || c.Contract != 0 || calls != 0 || len(backups) != 1 {
		t.Fatal("activation failure launched or committed", code, err, c, readErr, calls, backups, globErr)
	}
	log("injected migration failure: code=%d, contract=%d, launches=%d, backup=%s, error=%v", code, c.Contract, calls, filepath.Base(backups[0]), err)
	projectionSQL(t, dir, `DROP TRIGGER fail_activation`)
	if code, err := runParent(ctx, config.Default(dir, ""), []string{"run"}, opts); code != 0 || err != nil {
		t.Fatal(code, err)
	}
	checkActivationEndpoints(t, dir, s, log)
}

func checkActivationEndpoints(t *testing.T, dir string, s *store.Store, log func(string, ...any)) {
	ctx := context.Background()
	control := newConsoleControl(ctx, dir, "127.0.0.1:1", newConsoleSignals())
	launches := 0
	control.start = func(string, []string, string, string) (int, func() error, error) {
		launches++
		return 0, func() error { return nil }, nil
	}
	h := uiHandlerControl(s, dir, "127.0.0.1:1234", "127.0.0.1:1", nil, control)
	for _, path := range []string{"/run/control"} {
		body := `{}`
		if path == "/run/control" {
			body = `{"action":"start"}`
		}
		before := projectDBImage(t, dir)
		out := projectRequest(h, "POST", path, "application/json", body)
		if out.Code != 409 || !strings.Contains(out.Body.String(), "/execution") || launches != 0 || before != projectDBImage(t, dir) {
			t.Fatal("old endpoint changed activated DB or launched", path, out.Code, out.Body, launches)
		}
		log("%s -> HTTP %d %s; no DB writes or launch", path, out.Code, out.Body.String())
		setEndpointContract(t, dir, 0)
		out = projectRequest(h, "POST", path, "application/json", body)
		if out.Code != 200 || launches != 1 {
			t.Fatal("contract 0 control changed", path, out.Code, out.Body, launches)
		}
		launches = 0
		setEndpointContract(t, dir, 1)
	}
	// engine/start is now a cold-parent start, not an old run-control alias.
	control.support = func(context.Context, string) (executionSupport, error) {
		return executionSupport{Parent: 1, Child: 1}, nil
	}
	control.start = func(string, []string, string, string) (int, func() error, error) {
		launches++
		return 0, nil, errors.New("injected engine launch failure")
	}
	before := projectDBImage(t, dir)
	out := consolePost(h, "/engine/start", `{}`)
	if out.Code != 500 || launches != 1 || before != projectDBImage(t, dir) {
		t.Fatal(out.Code, out.Body, launches)
	}
	checkActivationComparison(t, s, h)
}

func checkActivationComparison(t *testing.T, s *store.Store, h http.Handler) {
	ctx := context.Background()
	goal := "theora-compare-endpoint"
	ref := graph.TaskRef{GoalID: goal, ID: "a", Isolated: true}
	if err := s.AddGoal(ctx, graph.Goal{ID: goal}, []graph.Task{{GoalID: goal, ID: "a", Status: graph.ReadyStatus, Compare: `{"pair":1}`}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"start", "stop"} {
		body := fmt.Sprintf(`{"goal":%q,"action":%q}`, goal, action)
		out := projectRequest(h, "POST", "/run/goal", "application/json", body)
		state, err := s.TaskExecution(ctx, ref)
		if out.Code != 200 || err != nil || state.Selected != (action == "start") {
			t.Fatal("comparison control changed", out.Code, out.Body, state, err)
		}
	}
}

type executionCall struct {
	key, role string
	request   codex.Request
	ctx       context.Context
	finish    chan struct{}
}

type executionScene struct {
	project string
	store   *store.Store
	deps    engine.Deps
	calls   chan executionCall
	waiting map[string]executionCall
}

func newExecutionScene(t *testing.T, project string, s *store.Store) *executionScene {
	gitTest(t, project, "init", "-b", "main")
	gitTest(t, project, "config", "user.name", "Test")
	gitTest(t, project, "config", "user.email", "test@local")
	writeTestFile(t, filepath.Join(project, ".gitignore"), ".theora/\n")
	writeTestFile(t, filepath.Join(project, "theora.gate.json"), `{"commands":[["go","version"]]}`)
	gitTest(t, project, "add", ".gitignore", "theora.gate.json")
	gitTest(t, project, "commit", "-m", "Execution fixture")
	repo, err := gitops.Open(context.Background(), project, "main")
	if err != nil {
		t.Fatal(err)
	}
	f := &executionScene{project: project, store: s, calls: make(chan executionCall, 32), waiting: make(map[string]executionCall)}
	provider := tellScript(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		if strings.HasPrefix(req.CacheKey, "design-chat:") {
			call := executionCall{key: "design", role: "designer", request: req, ctx: ctx, finish: make(chan struct{})}
			f.calls <- call
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		parts := strings.Split(req.CacheKey, "/")
		if len(parts) != 4 {
			return codex.Response{}, fmt.Errorf("unexpected fake request %s", req.CacheKey)
		}
		key, role := parts[0]+"/"+parts[1], parts[3]
		written := false
		for _, item := range req.Items {
			written = written || item.Name == "write_file"
		}
		if role == "implementer" && !written {
			data, _ := json.Marshal(map[string]string{"path": parts[0] + "-" + parts[1] + ".txt", "content": "kept edits\n"})
			return executionResponse("write_file", string(data)), nil
		}
		call := executionCall{key: key, role: role, request: req, ctx: ctx, finish: make(chan struct{})}
		f.calls <- call
		select {
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		case <-call.finish:
		}
		if role == "reviewer" {
			return executionResponse("submit_review", `{"verdict":"pass","summary":"Fixture checked","findings":[],"prior":[]}`), nil
		}
		return executionResponse("submit", `{"summary":"Fixture change","tests_run":["go version"]}`), nil
	})
	cfg := config.Default(project, config.DefaultRoles(project))
	role := engine.Role{Provider: "codex", Model: "fake-execution", ContextTokens: 166667}
	f.deps = engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: provider, Clock: clock{}, Limits: engineLimits(cfg),
		Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role}, ProjectPath: project, Branch: "main",
		RoleContractsDir: cfg.Project.RoleContracts, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Revision: func() string { return "" }}
	state, err := readRunState(project)
	if err != nil {
		t.Fatal(err)
	}
	f.deps.ParentState = state["parent"]
	f.deps.Limits.MaxParallelTasks, f.deps.Limits.TickInterval = 2, 5*time.Millisecond
	return f
}

func executionResponse(name, args string) codex.Response {
	return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "function_call", CallID: name, Name: name, Arguments: args}}}
}

func (f *executionScene) call(t *testing.T, key, role string) executionCall {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	wanted := key + "/" + role
	for {
		if call, ok := f.waiting[wanted]; ok {
			delete(f.waiting, wanted)
			if call.ctx.Err() == nil {
				return call
			}
		}
		select {
		case call := <-f.calls:
			f.waiting[call.key+"/"+call.role] = call
		case <-ctx.Done():
			t.Fatal("provider call missing", wanted)
			return executionCall{}
		}
	}
}

func (f *executionScene) status(t *testing.T, key string, want graph.Status) graph.Task {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ref, err := taskReference(key)
	if err != nil {
		t.Fatal(err)
	}
	for {
		task, err := f.store.Task(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		if task.Status == want {
			return task
		}
		if err := (clock{}).Wait(ctx, 5*time.Millisecond); err != nil {
			t.Fatal(key, task.Status, "want", want, err)
		}
	}
}

func (f *executionScene) finishTask(t *testing.T, call executionCall) {
	close(call.finish)
	review := f.call(t, call.key, "reviewer")
	close(review.finish)
	f.status(t, call.key, graph.Done)
}

func checkExecutionAssets(t *testing.T, f *executionScene, key string) {
	ref, _ := taskReference(key)
	runs, err := f.store.Runs(context.Background(), ref, nil)
	if err != nil || len(runs) == 0 {
		t.Fatal(runs, err)
	}
	tree := runs[len(runs)-1].Worktree
	name := strings.ReplaceAll(key, "/", "-") + ".txt"
	data, err := os.ReadFile(filepath.Join(tree, name))
	if err != nil || string(data) != "kept edits\n" {
		t.Fatal("lost stopped edits", string(data), err)
	}
	open, err := f.store.OpenRuns(context.Background(), ref)
	if err != nil || len(open) != 0 {
		t.Fatal("stop left open runs", open, err)
	}
}

func checkExecutionHistory(t *testing.T, f *executionScene, key string) {
	ref, _ := taskReference(key)
	runs, err := f.store.Runs(context.Background(), ref, nil)
	if err != nil || len(runs) == 0 {
		t.Fatal(runs, err)
	}
	tree, prepare := runs[0].Worktree, 0
	for _, run := range runs {
		if run.Stage == "prepare" {
			prepare++
		}
		if run.Attempt != 1 || run.Worktree != tree || run.FinishedAt.IsZero() {
			t.Fatal("duplicate attempt/tree or unfinished run", run, tree)
		}
	}
	if prepare != 1 {
		t.Fatal("prepared again", prepare)
	}
}

type executionBlock struct {
	mu      sync.Mutex
	used    bool
	entered chan struct{}
	publish bool
}

func (b *executionBlock) hold(ctx context.Context) bool {
	b.mu.Lock()
	first := !b.used
	b.used = true
	b.mu.Unlock()
	if first {
		close(b.entered)
		<-ctx.Done()
	}
	return first
}

type executionGate struct{ block *executionBlock }

func (g executionGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if g.block.hold(ctx) {
		return gate.Report{}, ctx.Err()
	}
	return gate.Run(ctx, dir, commands, opts)
}

// This is a cutpoint around real Git publication, not a replacement Git result.
type executionGit struct {
	engine.Git
	block *executionBlock
}

func (g executionGit) Bind(ctx context.Context, branch string) (engine.Git, error) {
	bound, err := g.Git.Bind(ctx, branch)
	return executionGit{Git: bound, block: g.block}, err
}

func (g executionGit) CasRef(ctx context.Context, ref, next, old string) (gitops.CommandResult, error) {
	if old != "" && strings.HasPrefix(ref, "refs/theora/") {
		if g.block.publish {
			result, err := g.Git.CasRef(ctx, ref, next, old)
			if err != nil {
				return result, err
			}
			g.block.hold(ctx)
			return result, ctx.Err()
		}
		if g.block.hold(ctx) {
			return gitops.CommandResult{}, ctx.Err()
		}
	}
	return g.Git.CasRef(ctx, ref, next, old)
}

func (f *executionScene) finishPending(t *testing.T, key string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ref, _ := taskReference(key)
	for {
		task, err := f.store.Task(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		if task.Status == graph.Done {
			return
		}
		select {
		case call := <-f.calls:
			if call.key == key {
				close(call.finish)
			} else {
				f.waiting[call.key+"/"+call.role] = call
			}
		default:
			if err := (clock{}).Wait(ctx, 5*time.Millisecond); err != nil {
				t.Fatal(key, task, err)
			}
		}
	}
}
