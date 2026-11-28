package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func seedSubmittedAttempt(t *testing.T, f *fixture) *attemptState {
	_, a := seedRestartAttempt(t, f)
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("t1.txt", "first\n"), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	return a
}

type stoppedCheckGate struct {
	mu      sync.Mutex
	calls   int
	stopAt  int
	entered chan struct{}
	tail    []byte
	units   []string
	elapsed time.Duration
	observe bool
}

func (*stoppedCheckGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g *stoppedCheckGate) Run(ctx context.Context, _ string, cmds [][]string, opts gate.Options) (gate.Report, error) {
	g.mu.Lock()
	g.calls++
	n := g.calls
	g.mu.Unlock()
	if n != g.stopAt {
		return gate.Report{Passed: true, Commands: []gate.CommandResult{{Argv: cmds[0]}}}, nil
	}
	if g.observe && opts.Observe != nil {
		opts.Observe(gate.Progress{Step: 1, Steps: len(cmds), Argv: cmds[0]})
	}
	closeOnce(g.entered)
	<-ctx.Done()
	cmd := gate.CommandResult{Argv: cmds[0], ExitCode: -1, Duration: g.elapsed, Tail: g.tail, Units: g.units}
	return gate.Report{Commands: []gate.CommandResult{cmd}}, ctx.Err()
}

func assertNoSalvage(t *testing.T, f *fixture, result string) {
	t.Helper()
	if strings.Contains(result, "salvage_patch") {
		t.Fatalf("stopped_check wrote salvage_patch: %s", result)
	}
	entries, err := os.ReadDir(filepath.Join(f.dir, ".theora", "salvage"))
	if err == nil && len(entries) != 0 {
		t.Fatalf("stopped_check created salvage files: %v", entries)
	}
}

func decodeStoppedResult(t *testing.T, raw string) *gate.StoppedCheck {
	t.Helper()
	var value struct {
		Stopped *gate.StoppedCheck `json:"stopped"`
	}
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		t.Fatalf("decode stopped result: %v (%s)", err, raw)
	}
	return value.Stopped
}

func caseStoppedCheckCandidate(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"gate", "checks"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) {
			checkStoppedCandidate(t, mode)
		}))
	}
}

func checkStoppedCandidate(t *testing.T, mode string) {
	tasks := oneTask()
	if mode == "checks" {
		tasks[0].Checks = [][]string{{"fixture", "check"}}
	}
	f := newFixture(t, tasks, nil)
	tail := []byte(strings.Repeat("t", 4<<10))
	g := &stoppedCheckGate{stopAt: 1, entered: make(chan struct{}), tail: tail, units: []string{"b", "c"}, elapsed: 12 * time.Second, observe: mode == "checks"}
	f.e.deps.Gate = g
	var round2Req string
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 1 {
			round2Req = requestText(req)
		}
		return writeSubmit("t1.txt", "change "+string(rune('1'+n))+"\n"), nil
	})
	var reviewProgress string
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		reviews := runsAt(f.runs("T-1"), "review")
		if len(reviews) > 0 {
			reviewProgress = reviews[len(reviews)-1].Progress
		}
		return passReview(), nil
	})

	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, g.entered)
	stage := "gate"
	if mode == "checks" {
		stage = "review"
		reviews := runsAt(f.runs("T-1"), "review")
		if len(reviews) != 1 || !strings.Contains(reviews[0].Progress, "fixture check") {
			t.Fatalf("checks progress missing while running: %+v", reviews)
		}
	}
	j := f.e.active[taskKey{"G-1", "T-1"}]
	selectExecution(t, f, "task", "stop", "G-1/T-1")
	f.tick()
	awaitAttempt(f, j)
	f.until(func() bool { return f.task("T-1").Status == graph.Paused })
	assertStoppedStageResult(t, f, stage, tail)

	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.done()
	if task := f.task("T-1"); task.Status != graph.Done || task.Attempt != 1 {
		t.Fatalf("task did not finish in attempt 1: %+v", task)
	}
	requireText(t, round2Req, "# Round 2", "# 사람이 멈춘 검사", "b, c", string(tail))
	if mode == "checks" && reviewProgress != "" {
		t.Fatalf("checks progress leaked into reviewer run: %q", reviewProgress)
	}
}

func assertStoppedStageResult(t *testing.T, f *fixture, stage string, tail []byte) {
	t.Helper()
	task := f.task("T-1")
	if task.Status != graph.Paused || task.PauseReason != graph.UserStop || task.Attempt != 1 {
		t.Fatalf("stopped task = %+v", task)
	}
	runs := f.runs("T-1")
	if got := resumeEntry(task, runs, 0); got != "implement" {
		t.Fatalf("resumeEntry = %q, want implement", got)
	}
	stageRuns := runsAt(runs, stage)
	if len(stageRuns) != 1 || stageRuns[0].Status != "failed" || stageRuns[0].Failure != graph.StoppedCheck {
		t.Fatalf("stopped %s run = %+v", stage, stageRuns)
	}
	assertNoSalvage(t, f, stageRuns[0].Result)
	stopped := decodeStoppedResult(t, stageRuns[0].Result)
	if stopped == nil || len(stopped.Commands) != 1 || stopped.Commands[0].Seconds != 12 || stopped.Commands[0].Tail != string(tail) || !reflect.DeepEqual(stopped.Commands[0].Units, []string{"b", "c"}) {
		t.Fatalf("stopped payload = %+v", stopped)
	}
}

func caseStoppedCheckMergedGate(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseStoppedCheckMergedGate)
}

func bubblecaseStoppedCheckMergedGate(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	tail := []byte(strings.Repeat("m", 4<<10))
	g := &stoppedCheckGate{stopAt: 2, entered: make(chan struct{}), tail: tail, units: []string{"m1", "m2"}, elapsed: 15 * time.Second}
	f.e.deps.Gate = g
	var movedHead, round2Req string
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 1 {
			round2Req = requestText(req)
		}
		return writeSubmit("t1.txt", "merged "+string(rune('1'+n))+"\n"), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			movedHead = f.commit(map[string]string{"other.txt": "moved\n"})
			f.moveMain(movedHead)
		}
		return passReview(), nil
	})

	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, g.entered)
	merges := runsAt(f.runs("T-1"), "merge")
	lock := readState(t, f).MergeLock
	if len(merges) != 1 || lock == nil || lock.Holder != "G-1/T-1" || lock.Run != merges[0].ID || lock.Since.IsZero() {
		t.Fatalf("merge lock state while held = %+v (merges=%+v)", lock, merges)
	}

	j := f.e.active[taskKey{"G-1", "T-1"}]
	selectExecution(t, f, "task", "stop", "G-1/T-1")
	f.tick()
	awaitAttempt(f, j)
	f.until(func() bool { return f.task("T-1").Status == graph.Paused })
	if lock := readState(t, f).MergeLock; lock != nil {
		t.Fatalf("merge lock not cleared after stop: %+v", lock)
	}
	assertStoppedMergedResume(t, f, movedHead, tail)

	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.done()
	if task := f.task("T-1"); task.Status != graph.Done || task.Attempt != 1 {
		t.Fatalf("merged stop did not finish in attempt 1: %+v", task)
	}
	requireText(t, round2Req, "# Round 2", "# 사람이 멈춘 검사", "m1, m2")
	if strings.Contains(round2Req, "# Merged tree") {
		t.Fatalf("merged stop sent mergedRoundMessage instead of stopped message")
	}
}

func assertStoppedMergedResume(t *testing.T, f *fixture, movedHead string, tail []byte) *mergedNext {
	t.Helper()
	task, runs := f.task("T-1"), f.runs("T-1")
	next := assertStoppedMergedRows(t, f, task, runs, movedHead)
	assertStoppedMergedState(t, f, task, next, tail)
	return next
}

func assertStoppedMergedRows(t *testing.T, f *fixture, task graph.Task, runs []store.Run, movedHead string) *mergedNext {
	t.Helper()
	if task.Status != graph.Paused || task.PauseReason != graph.UserStop || task.Attempt != 1 {
		t.Fatalf("stopped merged task = %+v", task)
	}
	merges := runsAt(runs, "merge")
	if len(merges) != 1 || merges[0].Status != "failed" || merges[0].Failure != graph.StoppedCheck {
		t.Fatalf("merge row = %+v", merges)
	}
	assertNoSalvage(t, f, merges[0].Result)
	next := mergeContinue(merges[0])
	if next == nil || next.Base != movedHead || next.GateRun == 0 {
		t.Fatalf("merge continue = %+v (want base %s)", next, movedHead)
	}
	inner := gateRunByID(runs, next.GateRun)
	if inner.ID != next.GateRun || inner.Failure != graph.StoppedCheck {
		t.Fatalf("inner merged gate = %+v", inner)
	}
	if got := resumeEntry(task, runs, 0); got != "implement" {
		t.Fatalf("resumeEntry for stopped merge = %q, want implement", got)
	}
	return next
}

func assertStoppedMergedState(t *testing.T, f *fixture, task graph.Task, next *mergedNext, tail []byte) {
	t.Helper()
	prior, err := f.e.resume(f.ctx, task)
	if err != nil || prior == nil {
		t.Fatalf("resume failed: %+v %v", prior, err)
	}
	got := []any{prior.entry, prior.round, prior.base, prior.candidate, prior.mergedGateDue, prior.packet.BaseCommit}
	want := []any{"implement", 2, next.Base, next.Candidate, true, next.Base}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("resumed merged state = %v, want %v", got, want)
	}
	requireText(t, prior.feedback, "# Round 2", "# 사람이 멈춘 검사", "m1, m2", string(tail))
	if strings.Contains(prior.feedback, "# Merged tree") || strings.Contains(prior.feedback, "flake면 그대로 submit") {
		t.Fatalf("resumed feedback used mergedRoundMessage: %s", prior.feedback)
	}
}

func caseStoppedCheckSwitchAndLoop(t *testing.T) {
	t.Parallel()
	t.Run("switch_interrupted", parallelFixtureBubble(checkSwitchGateInterrupted))
	t.Run("resume_and_loop", checkStoppedResumeAndLoop)
	t.Run("non_task_merge_lock", parallelFixtureBubble(checkNonTaskMergeLockState))
}

func checkSwitchGateInterrupted(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	g := &stoppedCheckGate{stopAt: 1, entered: make(chan struct{}), tail: []byte("tail"), units: []string{"u1"}, elapsed: 5 * time.Second}
	f.e.deps.Gate = g
	sw := &testSwitch{enabled: false}
	f.e.deps.Switch = sw
	f.tick()
	awaitSignal(t, f.waitCtx, g.entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	sw.pending = true
	f.e.LockSwitch()
	safe, err := f.e.CanSwitch(f.ctx)
	if err != nil || !safe {
		f.e.UnlockSwitch()
		t.Fatalf("gate stage not switchable: safe=%v err=%v", safe, err)
	}
	f.e.CancelSwitch()
	f.e.UnlockSwitch()
	awaitAttempt(f, j)
	gates := runsAt(f.runs("T-1"), "gate")
	if len(gates) != 1 || gates[0].Status != "interrupted" || gates[0].Failure != graph.Interrupted {
		t.Fatalf("rebuild switch closed gate as %+v, want interrupted", gates)
	}
}

func checkStoppedResumeAndLoop(t *testing.T) {
	t.Parallel()
	prepare := store.Run{ID: 1, Stage: "prepare", Status: "succeeded", Round: 1, BaseCommit: "b0"}
	stoppedGate := store.Run{ID: 2, Stage: "gate", Status: "failed", Failure: graph.StoppedCheck, Round: 1}
	stoppedReview := store.Run{ID: 3, Stage: "review", Status: "failed", Failure: graph.StoppedCheck, Round: 1}
	stoppedMerge := store.Run{ID: 4, Stage: "merge", Status: "failed", Failure: graph.StoppedCheck, Round: 1, Result: `{"continue":{"base":"b1","candidate":"c1","gate_run":5}}`}
	stoppedMergeNoContinue := store.Run{ID: 6, Stage: "merge", Status: "failed", Failure: graph.StoppedCheck, Round: 1, Result: `{}`}
	task := graph.Task{Status: graph.Paused, PauseReason: graph.UserStop, Attempt: 1}
	for _, tc := range []struct {
		name string
		runs []store.Run
		want string
	}{
		{"stopped gate", []store.Run{prepare, stoppedGate}, "implement"},
		{"stopped checks", []store.Run{prepare, stoppedReview}, "implement"},
		{"stopped merge with continue", []store.Run{prepare, stoppedMerge}, "implement"},
		{"stopped merge without continue", []store.Run{prepare, stoppedMergeNoContinue}, "merge_confirm"},
	} {
		if got := resumeEntry(task, tc.runs, 0); got != tc.want {
			t.Fatalf("%s: resumeEntry = %q, want %q", tc.name, got, tc.want)
		}
	}
	if prev := previousGateFailure([]store.Run{prepare, stoppedGate}, 2); prev.ID != 0 {
		t.Fatalf("stopped gate became repeat partner: %+v", prev)
	}
	if prev := previousGateFailure([]store.Run{prepare, {ID: 5, Stage: "gate", Status: "failed", Failure: graph.StoppedCheck, Round: 1, Worktree: "/p/.theora/worktrees/integration"}, stoppedMerge}, 2); prev.ID != 0 {
		t.Fatalf("stopped merge became repeat partner: %+v", prev)
	}
}

func checkNonTaskMergeLockState(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	for _, owner := range []mergeLockOwner{{Holder: "wiki", Run: 7}, {Holder: "curator"}} {
		if !f.e.tryLockMerge(owner) {
			t.Fatalf("tryLockMerge(%+v) failed", owner)
		}
		lock := readState(t, f).MergeLock
		if lock == nil || lock.Holder != owner.Holder || lock.Run != owner.Run || lock.Since.IsZero() {
			t.Fatalf("state for %+v = %+v", owner, lock)
		}
		f.e.unlockMerge()
		if after := readState(t, f).MergeLock; after != nil {
			t.Fatalf("merge lock remained after unlock for %+v: %+v", owner, after)
		}
	}
}
