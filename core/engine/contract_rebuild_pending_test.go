package engine

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func (g waitingGate) Run(ctx context.Context, path string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if filepath.Base(path) == "g1--t1--a1" {
		close(g.entered)
		select {
		case <-g.finish:
		case <-ctx.Done():
			return gate.Report{}, ctx.Err()
		}
	}
	return scriptGate{}.Run(ctx, path, commands, opts)
}

func awaitHeld(f *fixture, id, stage string) {
	for {
		j := f.e.active[taskKey{"g1", id}]
		j.mu.Lock()
		held := j.held && j.last.stage == stage
		j.mu.Unlock()
		if held {
			return
		}
		awaitSignal(f.t, f.waitCtx, f.woken)
	}
}

func awaitAttempt(f *fixture, j *job) {
	t := f.t
	select {
	case out := <-j.done:
		j.done <- out
	case <-f.waitCtx.Done():
		t.Fatal("attempt did not finish")
	}
}

func caseRebuildPendingCap(t *testing.T) {
	t.Parallel()
	f, finish := newWaitingBuild(t, nil)
	f.clock.advance(3*time.Minute - time.Nanosecond)
	f.tick()
	f.clock.advance(time.Nanosecond)
	f.tick()
	if gateRun := runsAt(f.runs("t1"), "gate")[0]; gateRun.Status != "running" {
		t.Fatal(gateRun)
	}
	close(finish)
	awaitHeld(f, "t1", "merge")
	switchBuild(t, f)
	gateRun := runsAt(f.runs("t1"), "gate")[0]
	if gateRun.Status != "succeeded" {
		t.Fatal(gateRun)
	}
	requireText(t, f.log.String(), `"level":"WARN"`, "rebuild wait cap reached")
}

type waitingGate struct {
	entered, finish chan struct{}
}

func newWaitingBuild(t *testing.T, finishImplement <-chan struct{}, paths ...string) (*fixture, chan struct{}) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}}, nil)
	g := waitingGate{make(chan struct{}), make(chan struct{})}
	f.deps.Gate = g
	enableBuild(f)
	entered := make(chan struct{})
	path := "t2.txt"
	if len(paths) > 0 {
		path = paths[0]
	}
	f.provider.set("t2/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-finishImplement:
			return writeSubmit(path, "done\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	awaitSignal(t, f.waitCtx, g.entered)
	commitBuildFile(f, "core/change.go", "change\n")
	f.tick()
	awaitBuild(f, f.e.building)
	f.tick()
	if f.e.switching == nil || !strings.Contains(f.log.String(), "rebuild ready; waiting") {
		t.Fatal("did not enter wait", f.log.String())
	}
	return f, g.finish
}

func switchBuild(t *testing.T, f *fixture) *ErrRestartInto {
	err := f.e.Run(f.ctx)
	var next *ErrRestartInto
	if !errors.As(err, &next) {
		t.Fatalf("expected switch: %v", err)
	}
	return next
}

func caseRebuildPendingCandidate(t *testing.T) {
	t.Parallel()
	f, finishGate := newWaitingBuild(t, nil)
	headA := f.e.switching.head
	f.clock.advance(rebuildWaitCap)
	f.tick()
	entered, finish := make(chan struct{}), make(chan struct{})
	f.e.deps.BuildCommand = func(ctx context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		if err := os.WriteFile(argv[3], []byte("partial B"), 0700); err != nil {
			return gate.CommandResult{}, err
		}
		close(entered)
		select {
		case <-finish:
		case <-ctx.Done():
		}
		return gate.CommandResult{ExitCode: 1}, nil
	}
	commitBuildFile(f, "core/change.go", "candidate B\n")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	if body, err := os.ReadFile(f.deps.BinaryPath + ".new"); err != nil || string(body) != headA {
		t.Fatalf("building B changed A: %q %v", body, err)
	}
	close(finish)
	awaitBuild(f, f.e.building)
	f.tick()
	if body, err := os.ReadFile(f.deps.BinaryPath + ".new"); err != nil || string(body) != headA || f.e.switching.head != headA {
		t.Fatalf("failed B changed A: %q %v, switching %s", body, err, f.e.switching.head)
	}
	if _, err := os.Stat(f.deps.BinaryPath + ".build"); !os.IsNotExist(err) {
		t.Fatalf("failed B left build output: %v", err)
	}
	close(finishGate)
	awaitHeld(f, "t1", "merge")
	switchBuild(t, f)
}

func enableBuild(f *fixture) {
	f.deps.BinaryPath = filepath.Join(f.t.TempDir(), "theora")
	f.deps.Revision = func() string { return f.base }
	f.deps.BuildCommand = func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		if argv[0] == "go" {
			return gate.CommandResult{}, os.WriteFile(argv[3], []byte(strings.TrimPrefix(argv[5], "-X github.com/almightie0214/igor-theora/core/engine.BuildRevision=")), 0700)
		}
		body, err := os.ReadFile(argv[0])
		return gate.CommandResult{Stdout: body}, err
	}
	f.e = New(f.deps)
}

func rebuildStageInputs() []contractInput {
	return []contractInput{
		{"RebuildCapKeepsStages", caseRebuildCapKeepsStages},
		{"RebuildCapWithWorkers", caseRebuildCapWithWorkers},
		{"RebuildHoldsFinishedImplement", caseRebuildHoldsFinishedImplement},
		{"RebuildHoldsConflictCommit", caseRebuildHoldsConflictCommit},
		{"RebuildMergeAfterLock", caseRebuildMergeAfterLock},
		{"RebuildWaitingPull", caseRebuildWaitingPull},
		{"RebuildPullLandsDuringStop", caseRebuildPullLandsDuringStop},
	}
}

type stageHoldGate struct {
	mu                                 sync.Mutex
	candidateEntered, candidateRelease chan struct{}
	mergedEntered, mergedRelease       chan struct{}
	candidateStarted, mergedStarted    bool
}

func (g *stageHoldGate) Run(ctx context.Context, path string, commands [][]string, opts gate.Options) (gate.Report, error) {
	g.mu.Lock()
	var entered, release chan struct{}
	switch filepath.Base(path) {
	case "g1--t1--a1":
		if !g.candidateStarted {
			g.candidateStarted = true
			entered, release = g.candidateEntered, g.candidateRelease
		}
	case "integration":
		if !g.mergedStarted {
			g.mergedStarted = true
			entered, release = g.mergedEntered, g.mergedRelease
		}
	}
	g.mu.Unlock()
	if entered != nil {
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
		}
	}
	return scriptGate{}.Run(ctx, path, commands, opts)
}

func caseRebuildCapKeepsStages(t *testing.T) {
	t.Parallel()
	tasks := []graph.Task{{ID: "t1", Touches: []string{"t1.txt"}}, {ID: "t2", Touches: []string{"t2.txt"}}, {ID: "t3", Touches: []string{"t3.txt"}}}
	f := newFixture(t, tasks, nil)
	g := &stageHoldGate{candidateEntered: make(chan struct{}), candidateRelease: make(chan struct{}), mergedEntered: make(chan struct{}), mergedRelease: make(chan struct{})}
	f.deps.Gate, f.deps.Limits.MaxParallelTasks = g, 3
	enableBuild(f)
	implement := make(chan struct{})
	f.provider.set("t3/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(implement)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.provider.set("t2/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		commitBuildFile(f, "other.txt", "new main\n")
		return passReview(), nil
	})
	f.tick()
	awaitSignal(t, f.waitCtx, g.candidateEntered)
	awaitSignal(t, f.waitCtx, g.mergedEntered)
	awaitSignal(t, f.waitCtx, implement)
	commitBuildFile(f, "core/change.go", "new binary\n")
	f.tick()
	awaitBuild(f, f.e.building)
	f.tick()
	f.clock.advance(rebuildWaitCap)
	f.tick()
	assertRunningStages(t, f)
	close(g.candidateRelease)
	awaitHeld(f, "t1", "merge")
	f.tick()
	assertRunningStages(t, f)
	close(g.mergedRelease)
	awaitAttempt(f, f.e.active[taskKey{"g1", "t2"}])
	if run := runsAt(f.runs("t2"), "merge")[0]; run.Status != "succeeded" {
		t.Fatal("active merge was interrupted", run)
	}
	switchBuild(t, f)
	merge := runsAt(f.runs("t1"), "merge")[0]
	if merge.Status != "interrupted" || !strings.Contains(merge.Result, `"held":true`) {
		t.Fatal("waiting merge was not recorded", merge)
	}
}

func assertRunningStages(t *testing.T, f *fixture) {
	if run := runsAt(f.runs("t1"), "gate")[0]; run.Status != "running" && run.Status != "succeeded" {
		t.Fatal("candidate gate was interrupted", run)
	}
	merges, gates := runsAt(f.runs("t2"), "merge"), runsAt(f.runs("t2"), "gate")
	if len(merges) != 1 || merges[0].Status != "running" || len(gates) != 2 || gates[1].Status != "running" {
		t.Fatal("active merge or its gate was interrupted", merges, gates)
	}
}

func caseRebuildCapWithWorkers(t *testing.T) {
	t.Parallel()
	f, finishGate := newWaitingBuild(t, nil)
	close(finishGate)
	awaitHeld(f, "t1", "merge")
	buildCtx, cancelBuild := context.WithCancel(f.ctx)
	building := &buildJob{cancel: cancelBuild, done: make(chan buildOutcome, 1)}
	go func() { <-buildCtx.Done(); building.done <- buildOutcome{err: buildCtx.Err()} }()
	readCtx, cancelRead := context.WithCancel(f.ctx)
	reading := &backgroundJob{cancel: cancelRead, done: make(chan error, 1)}
	go func() { <-readCtx.Done(); reading.done <- nil }()
	f.e.building, f.e.brief = building, reading
	f.e.LockSwitch()
	ordinary, ordinaryErr := f.e.CanSwitch(f.ctx, false)
	forced, forcedErr := f.e.CanSwitch(f.ctx, true)
	f.e.UnlockSwitch()
	if ordinaryErr != nil || forcedErr != nil || ordinary || !forced {
		t.Fatalf("worker verdicts: normal=%t/%v forced=%t/%v", ordinary, ordinaryErr, forced, forcedErr)
	}
	f.clock.advance(rebuildWaitCap)
	switchBuild(t, f)
	if buildCtx.Err() == nil || readCtx.Err() == nil {
		t.Fatal("forced switch did not stop remaining build and reader")
	}
}

func caseRebuildHoldsFinishedImplement(t *testing.T) {
	t.Parallel()
	finish := make(chan struct{})
	f, gateFinish := newWaitingBuild(t, finish)
	f.provider.set("t2/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "# Restart")
		return response(toolCall("submit", map[string]any{"summary": "continue", "tests_run": []string{}})), nil
	})
	close(finish)
	awaitHeld(f, "t2", "implement")
	first := runsAt(f.runs("t2"), "implement")[0]
	if first.Status != "running" || len(runsAt(f.runs("t2"), "capture")) != 0 {
		t.Fatal("completed implement opened capture", f.runs("t2"))
	}
	close(gateFinish)
	awaitHeld(f, "t1", "merge")
	head := f.e.switching.head
	switchBuild(t, f)
	if run := runsAt(f.runs("t2"), "implement")[0]; run.Status != "interrupted" {
		t.Fatal(run)
	}
	f.deps.Revision = func() string { return head }
	f.deps.Gate = scriptGate{}
	f.e = New(f.deps)
	f.done()
	impl := runsAt(f.runs("t2"), "implement")
	captures := runsAt(f.runs("t2"), "capture")
	var result attemptRunResult
	if len(impl) != 2 || json.Unmarshal([]byte(impl[1].Result), &result) != nil || result.ContinuedFrom != first.ID || impl[1].Attempt != first.Attempt || impl[1].Round != first.Round || len(captures) != 1 || captures[0].ID <= impl[1].ID {
		t.Fatal("submitted implement did not continue before capture", impl, captures)
	}
}

func caseRebuildHoldsConflictCommit(t *testing.T) {
	t.Parallel()
	f, _ := newConflictFixture(t)
	a := seedConflictBoundary(t, f)
	f.e.continueConflictRound(a)
	if err := f.e.moveConflictTree(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.worktree, "base.txt"), []byte("resolved\n"), 0600); err != nil {
		t.Fatal(err)
	}
	commit, err := f.git.Capture(f.ctx, a.worktree, gitops.Message{Summary: "resolve", Task: "g1/t1", Attempt: 1, Round: 2})
	if err != nil {
		t.Fatal(err)
	}
	s := &testSwitch{}
	f.deps.Switch, f.e.deps.Switch = s, s
	ready, proceed := make(chan struct{}), make(chan struct{})
	f.e.beforeAttempt = func() { close(ready); <-proceed }
	prior := mustRestartConflict(t, f, a.task)
	f.e.launch(f.ctx, a.task, prior)
	awaitSignal(t, f.waitCtx, ready)
	s.pending = true
	close(proceed)
	awaitHeld(f, "t1", "implement")
	checkConflictHeld(t, f)
	s.pending = false
	f.deps.Gate = f.e.deps.Gate
	f.e = New(f.deps)
	f.tick()
	f.waitJobs()
	f.tick()
	if task := f.task("t1"); task.Status != graph.Done {
		t.Fatalf("conflict restart did not complete: %+v runs=%+v logs=%s", task, f.runs("t1"), f.log.String())
	}
	impl, captures := runsAt(f.runs("t1"), "implement"), runsAt(f.runs("t1"), "capture")
	if len(impl) != 3 || impl[1].Round != 2 || impl[1].Status != "interrupted" || impl[2].Round != 2 || impl[2].Status != "succeeded" || captures[len(captures)-1].CandidateCommit != "" {
		t.Fatal("requestless conflict implement did not reopen", impl, captures)
	}
	var captured attemptRunResult
	if json.Unmarshal([]byte(captures[len(captures)-1].Result), &captured) != nil || captured.CandidateCommit != commit {
		t.Fatal("conflict commit was not adopted again", commit, captures)
	}
}

func checkConflictHeld(t *testing.T, f *fixture) {
	impl := runsAt(f.runs("t1"), "implement")
	before := len(runsAt(f.runs("t1"), "capture"))
	events, err := f.db.Events(f.ctx, impl[len(impl)-1].ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == "model_request" {
			t.Fatal("adoption requested a model", events)
		}
	}
	f.e.LockSwitch()
	safe, err := f.e.CanSwitch(f.ctx, false)
	if safe && err == nil {
		f.e.CancelSwitch()
	}
	f.e.UnlockSwitch()
	if err != nil || !safe || len(runsAt(f.runs("t1"), "capture")) != before {
		t.Fatal("requestless implement was not safely held", safe, err)
	}
	awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
	if err := f.e.Leave(f.ctx); err != nil {
		t.Fatal(err)
	}
}

func caseRebuildMergeAfterLock(t *testing.T) {
	t.Parallel()
	f, finishGate := newWaitingBuild(t, nil)
	j := f.e.active[taskKey{"g1", "t1"}]
	notice := make(chan struct{}, 2)
	wake := f.e.deps.AfterWake
	f.e.deps.AfterWake = func() {
		wake()
		if j.mu.TryLock() {
			held := j.held && j.last.stage == "merge"
			j.mu.Unlock()
			if held {
				select {
				case notice <- struct{}{}:
				default:
				}
			}
		}
	}
	f.e.mergeMu.Lock()
	close(finishGate)
	awaitSignal(t, f.waitCtx, notice)
	candidate := runsAt(f.runs("t1"), "merge")[0].CandidateCommit
	f.e.mergeMu.Unlock()
	awaitSignal(t, f.waitCtx, notice)
	switchBuild(t, f)
	first := runsAt(f.runs("t1"), "merge")[0]
	if first.Status != "interrupted" || !strings.Contains(first.Result, `"held":true`) || f.publishedHead() == candidate {
		t.Fatal("pending merge published after locking", first)
	}
	head := f.e.switching.head
	f.deps.Revision, f.deps.Gate = func() string { return head }, scriptGate{}
	f.provider.set("t2/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return writeSubmit("t2.txt", "done\n"), nil
	})
	f.e = New(f.deps)
	f.done()
	merges := runsAt(f.runs("t1"), "merge")
	if len(merges) != 2 || merges[1].CandidateCommit != candidate || merges[1].Status != "succeeded" || merges[1].Attempt != first.Attempt || merges[1].Round != first.Round {
		t.Fatal("merge did not continue with the same candidate", merges)
	}
}

func caseRebuildPullLandsDuringStop(t *testing.T) {
	t.Parallel()
	f, h, c := newPullFixture(t, oneTask())
	s := &testSwitch{}
	f.deps.Switch = s
	f.e = New(f.deps)
	f.tick()
	pullWait(t, f, c)
	intent := lastPullIntent(t, f)
	var landed string
	h.onDisable = func() { landed = landPull(f, h, intent.Pull.Branch, f.base, intent.Commit, false) }
	s.pending = true
	f.e.LockSwitch()
	safe, err := f.e.CanSwitch(f.ctx, false)
	if err == nil && safe {
		f.e.CancelSwitch()
	}
	f.e.UnlockSwitch()
	if err != nil || !safe {
		t.Fatal("waiting PR blocked switch", safe, err)
	}
	awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
	if err := f.e.Leave(f.ctx); err != nil {
		t.Fatal(err)
	}
	run, task := runsAt(f.runs("t1"), "merge")[0], f.task("t1")
	if landed == "" || run.Status != "succeeded" || task.Status != graph.Done || task.MergedCommit != landed {
		t.Fatal("confirmed PR publication lost its successful result", run, task, landed)
	}
}

func caseRebuildWaitingPull(t *testing.T) {
	t.Parallel()
	f, h, c := newPullFixture(t, oneTask())
	s := &testSwitch{}
	f.deps.Switch = s
	f.e = New(f.deps)
	f.tick()
	pullWait(t, f, c)
	intent := lastPullIntent(t, f)
	gateCount := len(runsAt(f.runs("t1"), "gate"))
	s.pending = true
	f.e.LockSwitch()
	safe, err := f.e.CanSwitch(f.ctx, false)
	if err == nil && safe {
		f.e.CancelSwitch()
	}
	f.e.UnlockSwitch()
	if err != nil || !safe {
		t.Fatal("waiting PR blocked switch", safe, err)
	}
	awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
	if err := f.e.Leave(f.ctx); err != nil {
		t.Fatal(err)
	}
	first := runsAt(f.runs("t1"), "merge")[0]
	if first.Status != "interrupted" || !strings.Contains(first.Result, `"held":true`) || h.disabled != 1 || pullSnapshot(h, intent.Pull.Branch).AutoMergeRequest != nil {
		t.Fatal("waiting PR did not disable and record held", first)
	}
	s.pending = false
	f.e = New(f.deps)
	f.tick()
	wait := pullWait(t, f, c)
	if next := lastPullIntent(t, f); next.Commit != intent.Commit || len(runsAt(f.runs("t1"), "gate")) != gateCount {
		t.Fatal("PR restart changed candidate or reran gate", next, intent)
	}
	landPull(f, h, intent.Pull.Branch, f.base, intent.Commit, false)
	close(wait)
	f.done()
}
