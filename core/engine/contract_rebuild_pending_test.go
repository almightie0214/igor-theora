package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// A restart can reach the candidate gate again, so the signal closes only once.
var gateSignals sync.Map

func closeOnce(ch chan struct{}) {
	value, _ := gateSignals.LoadOrStore(ch, &sync.Once{})
	value.(*sync.Once).Do(func() { close(ch) })
}

// waitingGate holds the candidate gate until the test releases it.
type waitingGate struct {
	entered, finish chan struct{}
}

func (g waitingGate) Run(ctx context.Context, path string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if filepath.Base(path) == "g1--t1--a1" {
		closeOnce(g.entered)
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
		if j == nil {
			f.t.Fatalf("attempt %s did not start before waiting for %s", id, stage)
		}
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
	if j == nil {
		t.Fatal("attempt did not start")
	}
	// A synchronous tick can already have consumed this job's outcome.
	if f.e.active[taskKey{j.task.GoalID, j.task.ID}] != j {
		return
	}
	select {
	case out := <-j.done:
		j.done <- out
	case <-f.waitCtx.Done():
		t.Fatal("attempt did not finish")
	}
}

func caseRebuildPendingWait(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRebuildPendingWait)
}

func bubblecaseRebuildPendingWait(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	entered, finish := make(chan struct{}), make(chan struct{})
	f.deps.Git = cacheGit{f.git, func(ctx context.Context) {
		close(entered)
		select {
		case <-finish:
		case <-ctx.Done():
		}
	}}
	enableBuild(f)
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	commitBuildFile(f, "core/change.go", "new binary\n")
	f.tick()
	awaitBuild(f, f.e.building)
	f.tick()
	f.clock.advance(3*time.Minute - time.Nanosecond)
	f.tick()
	f.clock.advance(time.Nanosecond)
	f.tick()
	if capture := runsAt(f.runs("t1"), "capture"); len(capture) != 1 || capture[0].Status != "running" || len(runsAt(f.runs("t1"), "gate")) != 0 {
		t.Fatal("preexisting capture was interrupted", f.runs("t1"))
	}
	capture := runsAt(f.runs("t1"), "capture")[0]
	if got, want := readState(t, f).SwitchWaits, []workState{{Task: "g1/t1", Stage: "capture", Run: capture.ID}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("capture wait observation = %+v, want %+v", got, want)
	}
	close(finish)
	awaitHeld(f, "t1", "merge")
	switchBuild(t, f)
	for _, stage := range []string{"capture", "gate", "review"} {
		if runs := runsAt(f.runs("t1"), stage); len(runs) != 1 || runs[0].Status != "succeeded" {
			t.Fatal("preexisting capture did not continue through gate and review", stage, runs)
		}
	}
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
	for _, outcome := range []string{"success", "failure"} {
		t.Run(outcome, parallelFixtureBubble(func(t *testing.T) {

			checkRebuildNextBuild(t, outcome)
		}))
	}
}

func enableBuild(f *fixture) {
	f.deps.BinaryPath = filepath.Join(f.t.TempDir(), "theora")
	f.deps.Revision = func() string { return f.base }
	f.deps.BuildCommand = func(_ context.Context, _ string, argv []string, _ gate.Options) (gate.CommandResult, error) {
		if argv[0] == "npm" {
			return gate.CommandResult{}, nil
		}
		if argv[0] == "go" {
			head, _, _ := strings.Cut(strings.TrimPrefix(argv[6], "-X github.com/almightie0214/igor-theora/core/engine.BuildRevision="), " ")
			return gate.CommandResult{}, os.WriteFile(argv[4], []byte(head), 0700)
		}
		body, err := os.ReadFile(argv[0])
		return gate.CommandResult{Stdout: body}, err
	}
	f.e = New(f.deps)
}

func rebuildStageInputs() []contractInput {
	return []contractInput{
		{"RebuildWaitKeepsStages", caseRebuildWaitKeepsStages},
		{"RebuildWaitWithWorkers", caseRebuildWaitWithWorkers},
		{"RebuildHoldsFinishedImplement", caseRebuildHoldsFinishedImplement},
		{"RebuildMergeAfterLock", caseRebuildMergeAfterLock},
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

func caseRebuildWaitKeepsStages(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRebuildWaitKeepsStages)
}

func bubblecaseRebuildWaitKeepsStages(t *testing.T) {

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
	f.clock.advance(4 * time.Minute)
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

func caseRebuildWaitWithWorkers(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRebuildWaitWithWorkers)
}

func bubblecaseRebuildWaitWithWorkers(t *testing.T) {

	f, finishGate := newWaitingBuild(t, nil)
	close(finishGate)
	awaitHeld(f, "t1", "merge")
	buildCtx, cancelBuild := context.WithCancel(f.ctx)
	building := &buildJob{head: f.e.switching.head, cancel: cancelBuild, done: make(chan buildOutcome, 1)}
	readCtx, cancelRead := context.WithCancel(f.ctx)
	reading := &backgroundJob{cancel: cancelRead, done: make(chan error, 1)}
	finishBuild, finishRead := make(chan struct{}), make(chan struct{})
	go func() {
		select {
		case <-finishBuild:
		case <-buildCtx.Done():
		}
		building.done <- buildOutcome{}
	}()
	go func() {
		select {
		case <-finishRead:
		case <-readCtx.Done():
		}
		reading.done <- nil
	}()
	f.e.building, f.e.check = building, reading
	f.clock.advance(4 * time.Minute)
	f.tick()
	state := readState(t, f)
	if want := []workState{{Stage: "build"}, {Stage: "check"}}; !reflect.DeepEqual(state.SwitchWaits, want) {
		t.Fatalf("worker waits = %+v, want %+v", state.SwitchWaits, want)
	}
	if want := []workState{{Stage: "check"}}; !reflect.DeepEqual(state.Background, want) {
		t.Fatalf("background = %+v, want %+v", state.Background, want)
	}
	f.e.LockSwitch()
	safe, err := f.e.CanSwitch(f.ctx)
	f.e.UnlockSwitch()
	if err != nil || safe || buildCtx.Err() != nil || readCtx.Err() != nil {
		t.Fatalf("unfinished workers must keep waiting: safe=%t err=%v build=%v read=%v", safe, err, buildCtx.Err(), readCtx.Err())
	}
	close(finishBuild)
	awaitBuild(f, building)
	f.e.LockSwitch()
	safe, err = f.e.CanSwitch(f.ctx)
	f.e.UnlockSwitch()
	if err != nil || safe {
		t.Fatalf("reader must still block after build completes: %t %v", safe, err)
	}
	f.tick()
	if got, want := readState(t, f).SwitchWaits, []workState{{Stage: "check"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("completed build left waits = %+v, want %+v", got, want)
	}
	close(finishRead)
	if err := waitBackground(f.waitCtx, reading); err != nil {
		t.Fatal(err)
	}
	switchBuild(t, f)
}

func caseRebuildHoldsFinishedImplement(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRebuildHoldsFinishedImplement)
}

func bubblecaseRebuildHoldsFinishedImplement(t *testing.T) {

	finish := make(chan struct{})
	f, gateFinish := newWaitingBuild(t, finish)
	f.provider.set("t2/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "# Goal")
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
	if len(impl) != 2 || impl[1].Attempt != first.Attempt || impl[1].Round != first.Round || len(captures) != 1 || captures[0].ID <= impl[1].ID {
		t.Fatal("submitted implement did not restart before capture", impl, captures)
	}
}

func caseRebuildMergeAfterLock(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRebuildMergeAfterLock)
}

func bubblecaseRebuildMergeAfterLock(t *testing.T) {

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
	if !f.e.tryLockMerge() {
		t.Fatal("merge lock already held")
	}
	close(finishGate)
	awaitSignal(t, f.waitCtx, notice)
	candidate := runsAt(f.runs("t1"), "merge")[0].CandidateCommit
	f.e.unlockMerge()
	synctest.Wait()
	switchBuild(t, f)
	first := runsAt(f.runs("t1"), "merge")[0]
	if first.Status != "interrupted" || !strings.Contains(first.Result, `"held":true`) || f.publishedHead() == candidate {
		t.Fatal("pending merge published after locking", first)
	}
	heading := f.e.switching.head
	f.deps.Revision, f.deps.Gate = func() string { return heading }, scriptGate{}
	f.provider.set("t2/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return writeSubmit("t2.txt", "done\n"), nil
	})
	f.e = New(f.deps)
	f.done()
	// The restart repeats capture, gate and review from the recorded runs before merging again.
	merges := runsAt(f.runs("t1"), "merge")
	if len(merges) != 2 || merges[1].Status != "succeeded" || merges[1].Attempt != first.Attempt || merges[1].Round != first.Round {
		t.Fatal("restart did not merge the attempt again", merges)
	}
	if len(runsAt(f.runs("t1"), "gate")) != 2 || len(runsAt(f.runs("t1"), "capture")) != 2 || len(runsAt(f.runs("t1"), "review")) != 2 {
		t.Fatal("restart skipped the gate or review of its recorded candidate", f.runs("t1"))
	}
	if task := f.task("t1"); task.Status != graph.Done {
		t.Fatalf("restart did not finish the Task: %+v", task)
	}
}
