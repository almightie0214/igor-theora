package engine

import (
	"context"
	"errors"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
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

func (waitingGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g waitingGate) Run(ctx context.Context, path string, commands [][]string, opts gate.Options) (gate.Report, error) {
	if filepath.Base(path) == "G-1--T-1--a1" {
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
		j := f.e.active[taskKey{"G-1", id}]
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
	f.deps.Git = captureWaitGit{f.git, func(ctx context.Context) {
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
	if capture := runsAt(f.runs("T-1"), "capture"); len(capture) != 1 || capture[0].Status != "running" || len(runsAt(f.runs("T-1"), "gate")) != 0 {
		t.Fatal("preexisting capture was interrupted", f.runs("T-1"))
	}
	capture := runsAt(f.runs("T-1"), "capture")[0]
	if got, want := readState(t, f).SwitchWaits, []workState{{Task: "G-1/T-1", Stage: "capture", Run: capture.ID}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("capture wait observation = %+v, want %+v", got, want)
	}
	close(finish)
	awaitHeld(f, "T-1", "merge")
	switchBuild(t, f)
	for _, stage := range []string{"capture", "gate", "review"} {
		if runs := runsAt(f.runs("T-1"), stage); len(runs) != 1 || runs[0].Status != "succeeded" {
			t.Fatal("preexisting capture did not continue through gate and review", stage, runs)
		}
	}
}

func holdReviewer(f *fixture, task string) (chan struct{}, chan struct{}) {
	entered, finish := make(chan struct{}), make(chan struct{})
	f.provider.set(task+"/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		closeOnce(entered)
		select {
		case <-finish:
			return passReview(), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	return entered, finish
}

func newWaitingBuild(t *testing.T, finishImplement <-chan struct{}, paths ...string) (*fixture, chan struct{}) {
	f := newFixture(t, []graph.Task{{ID: "T-1", Touches: []string{"t1.txt"}}, {ID: "T-2", Touches: []string{"t2.txt"}}}, nil)
	enableBuild(f)
	reviewEntered, reviewFinish := holdReviewer(f, "T-1")
	entered := make(chan struct{})
	path := "t2.txt"
	if len(paths) > 0 {
		path = paths[0]
	}
	f.provider.set("T-2/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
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
	awaitSignal(t, f.waitCtx, reviewEntered)
	commitBuildFile(f, "core/change.go", "change\n")
	f.tick()
	awaitBuild(f, f.e.building)
	f.tick()
	if f.e.switching == nil || !strings.Contains(f.log.String(), "rebuild ready; waiting") {
		t.Fatal("did not enter wait", f.log.String())
	}
	return f, reviewFinish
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
		{"RebuildSwitchPoints", caseRebuildSwitchPoints},
		{"RebuildWaitWithWorkers", caseRebuildWaitWithWorkers},
		{"RebuildHoldsFinishedImplement", caseRebuildHoldsFinishedImplement},
		{"RebuildMergeAfterLock", caseRebuildMergeAfterLock},
	}
}

type switchGate struct {
	mu      sync.Mutex
	target  string
	entered chan struct{}
	started bool
}

func (*switchGate) Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error) {
	return unexpectedPrepare()
}

func (g *switchGate) Run(ctx context.Context, path string, commands [][]string, opts gate.Options) (gate.Report, error) {
	g.mu.Lock()
	hold := !g.started && filepath.Base(path) == g.target
	if hold {
		g.started = true
	}
	g.mu.Unlock()
	if hold {
		closeOnce(g.entered)
		<-ctx.Done()
		return gate.Report{}, ctx.Err()
	}
	return scriptGate{}.Run(ctx, path, commands, opts)
}

func caseRebuildSwitchPoints(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"checks", "gate", "merged-gate", "landing-check"} {
		t.Run(stage, parallelFixtureBubble(func(t *testing.T) {
			if stage == "landing-check" {
				checkRebuildSwitchLandingCheck(t)
				return
			}
			checkRebuildSwitchAttemptStage(t, stage)
		}))
	}
}

func checkRebuildSwitchAttemptStage(t *testing.T, stage string) {
	tasks := oneTask()
	target := "G-1--T-1--a1"
	if stage == "checks" {
		tasks[0].Checks = [][]string{{"fixture", "pass"}}
	}
	if stage == "merged-gate" {
		target = "integration"
	}
	f := newFixture(t, tasks, nil)
	g := &switchGate{target: target, entered: make(chan struct{})}
	f.deps.Gate = g
	enableBuild(f)
	if stage == "merged-gate" {
		f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				commitBuildFile(f, "other.txt", "new main\n")
			}
			return passReview(), nil
		})
	}
	f.tick()
	awaitSignal(t, f.waitCtx, g.entered)
	commitBuildFile(f, "core/change.go", "new binary\n")
	f.tick()
	awaitBuild(f, f.e.building)
	switchBuild(t, f)
	assertSwitchInterruptedStage(t, f, stage)
	head := f.e.switching.head
	f.deps.Revision, f.deps.Gate = func() string { return head }, scriptGate{}
	f.e = New(f.deps)
	f.done()
	assertSwitchResumedFromCapture(t, f, stage)
}

func assertSwitchInterruptedStage(t *testing.T, f *fixture, stage string) {
	t.Helper()
	if f.task("T-1").Status != graph.Running {
		t.Fatalf("%s switch did not keep task running: %+v", stage, f.task("T-1"))
	}
	switch stage {
	case "checks":
		assertInterruptedLastRun(t, f, "review", 1)
		if f.provider.count("T-1/reviewer") != 0 {
			t.Fatalf("checks switch ran reviewer: %d", f.provider.count("T-1/reviewer"))
		}
	case "gate":
		assertInterruptedLastRun(t, f, "gate", 1)
	case "merged-gate":
		assertInterruptedLastRun(t, f, "merge", 1)
		assertInterruptedLastRun(t, f, "gate", 2)
	}
}

func assertInterruptedLastRun(t *testing.T, f *fixture, stage string, wantCount int) {
	t.Helper()
	runs := runsAt(f.runs("T-1"), stage)
	if len(runs) != wantCount || runs[wantCount-1].Status != "interrupted" || runs[wantCount-1].Failure != graph.Interrupted {
		t.Fatalf("%s runs = %+v, want %d ending interrupted", stage, runs, wantCount)
	}
}

func assertSwitchResumedFromCapture(t *testing.T, f *fixture, stage string) {
	t.Helper()
	runs := f.runs("T-1")
	if f.task("T-1").Status != graph.Done || len(runsAt(runs, "prepare")) != 1 || len(runsAt(runs, "implement")) != 1 || len(runsAt(runs, "capture")) != 2 {
		t.Fatalf("%s restart did not resume from capture: %+v", stage, runs)
	}
	if stage == "checks" && len(runsAt(runs, "review")) != 2 {
		t.Fatalf("checks restart review count: %+v", runsAt(runs, "review"))
	}
	if stage == "gate" && len(runsAt(runs, "gate")) != 2 {
		t.Fatalf("gate restart gate count: %+v", runsAt(runs, "gate"))
	}
	if stage == "merged-gate" && len(runsAt(runs, "merge")) != 2 {
		t.Fatalf("merged-gate restart merge count: %+v", runsAt(runs, "merge"))
	}
}

func checkRebuildSwitchLandingCheck(t *testing.T) {
	f := newCheckFixture(t, `{"run_allow":[]}`)
	enableBuild(f)
	entered := make(chan struct{})
	f.provider.set("check/checker", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			closeOnce(entered)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		return response(toolCall("submit_check", agent.Check{Items: []agent.CheckItem{{Item: "확인", Result: "pass", Reason: "ok", Evidence: []string{}}}})), nil
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	commitBuildFile(f, "core/change.go", "new binary\n")
	f.tick()
	awaitBuild(f, f.e.building)
	f.e.LockSwitch()
	safe, err := f.e.CanSwitch(f.ctx)
	f.e.UnlockSwitch()
	if err != nil || !safe {
		t.Fatalf("landing check blocked switch: safe=%t err=%v", safe, err)
	}
	switchBuild(t, f)
	runs := checkRuns(t, f)
	if len(runs) != 1 || runs[0].Status != "interrupted" || runs[0].Failure != graph.Interrupted {
		t.Fatalf("switch did not interrupt landing check: %+v", runs)
	}
	checkLandingPending(t, f, 1)
	head := f.e.switching.head
	f.deps.Revision = func() string { return head }
	f.e = New(f.deps)
	f.tick()
	run := finishCheck(t, f)
	if run.Status != "succeeded" {
		t.Fatalf("landing check did not run again after switch: %+v", run)
	}
	checkLandingPending(t, f, 0)
}

func caseRebuildWaitWithWorkers(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRebuildWaitWithWorkers)
}

func bubblecaseRebuildWaitWithWorkers(t *testing.T) {

	f, finishGate := newWaitingBuild(t, nil)
	close(finishGate)
	awaitHeld(f, "T-1", "merge")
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
	f.e.building, f.e.retro = building, reading
	f.clock.advance(4 * time.Minute)
	f.tick()
	state := readState(t, f)
	if want := []workState{{Stage: "build"}, {Stage: "retro"}}; !reflect.DeepEqual(state.SwitchWaits, want) {
		t.Fatalf("worker waits = %+v, want %+v", state.SwitchWaits, want)
	}
	if want := []workState{{Stage: "retro"}}; !reflect.DeepEqual(state.Background, want) {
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
	if got, want := readState(t, f).SwitchWaits, []workState{{Stage: "retro"}}; !reflect.DeepEqual(got, want) {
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
	f.provider.set("T-2/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		t.Error("submitted implement ran again instead of resuming at capture")
		return response(toolCall("submit", map[string]any{"summary": "continue", "tests_run": []string{}})), nil
	})
	close(finish)
	awaitHeld(f, "T-2", "implement")
	first := runsAt(f.runs("T-2"), "implement")[0]
	if first.Status != "running" || len(runsAt(f.runs("T-2"), "capture")) != 0 {
		t.Fatal("completed implement opened capture", f.runs("T-2"))
	}
	close(gateFinish)
	awaitHeld(f, "T-1", "merge")
	head := f.e.switching.head
	switchBuild(t, f)
	if run := runsAt(f.runs("T-2"), "implement")[0]; run.Status != "interrupted" {
		t.Fatal(run)
	}
	f.deps.Revision = func() string { return head }
	f.deps.Gate = scriptGate{}
	f.e = New(f.deps)
	f.done()
	impl := runsAt(f.runs("T-2"), "implement")
	captures := runsAt(f.runs("T-2"), "capture")
	if len(impl) != 1 || len(captures) != 1 || captures[0].Attempt != first.Attempt || captures[0].Round != first.Round || captures[0].ID <= first.ID {
		t.Fatal("submitted implement did not resume at capture", impl, captures)
	}
}

func caseRebuildMergeAfterLock(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRebuildMergeAfterLock)
}

func bubblecaseRebuildMergeAfterLock(t *testing.T) {

	f, finishGate := newWaitingBuild(t, nil)
	j := f.e.active[taskKey{"G-1", "T-1"}]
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
	if !f.e.tryLockMerge(mergeLockOwner{Holder: "test"}) {
		t.Fatal("merge lock already held")
	}
	close(finishGate)
	awaitSignal(t, f.waitCtx, notice)
	candidate := runsAt(f.runs("T-1"), "merge")[0].CandidateCommit
	f.e.unlockMerge()
	synctest.Wait()
	switchBuild(t, f)
	first := runsAt(f.runs("T-1"), "merge")[0]
	if first.Status != "interrupted" || !strings.Contains(first.Result, `"held":true`) || f.publishedHead() == candidate {
		t.Fatal("pending merge published after locking", first)
	}
	heading := f.e.switching.head
	f.deps.Revision, f.deps.Gate = func() string { return heading }, scriptGate{}
	f.provider.set("T-2/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		return writeSubmit("t2.txt", "done\n"), nil
	})
	f.e = New(f.deps)
	f.done()
	// The restart repeats capture, gate and review from the recorded runs before merging again.
	merges := runsAt(f.runs("T-1"), "merge")
	if len(merges) != 2 || merges[1].Status != "succeeded" || merges[1].Attempt != first.Attempt || merges[1].Round != first.Round {
		t.Fatal("restart did not merge the attempt again", merges)
	}
	if len(runsAt(f.runs("T-1"), "gate")) != 2 || len(runsAt(f.runs("T-1"), "capture")) != 2 || len(runsAt(f.runs("T-1"), "review")) != 2 {
		t.Fatal("restart skipped the gate or review of its recorded candidate", f.runs("T-1"))
	}
	if task := f.task("T-1"); task.Status != graph.Done {
		t.Fatalf("restart did not finish the Task: %+v", task)
	}
}

type captureWaitGit struct {
	Git
	hold func(context.Context)
}

func (g captureWaitGit) Capture(ctx context.Context, path string, msg gitops.Message) (string, error) {
	g.hold(ctx)
	return g.Git.Capture(ctx, path, msg)
}
