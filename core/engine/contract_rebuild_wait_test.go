package engine

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

func caseRebuildWaitStartsAttempt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRebuildWaitStartsAttempt)
}

func bubblecaseRebuildWaitStartsAttempt(t *testing.T) {

	f := newFixture(t, twoReviewTasks(), nil)
	selectExecution(t, f, "task", "stop", "G-1/T-2")
	enableBuild(f)
	reviewEntered, reviewFinish := holdReviewer(f, "T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, reviewEntered)
	commitBuildFile(f, "core/change.go", "new binary\n")
	f.tick()
	awaitBuild(f, f.e.building)
	f.tick()
	if f.e.switching == nil {
		t.Fatal("did not enter replacement wait")
	}
	selectExecution(t, f, "task", "start", "G-1/T-2")
	f.tick()
	awaitHeld(f, "T-2", "implement")
	prepare, implement := runsAt(f.runs("T-2"), "prepare"), runsAt(f.runs("T-2"), "implement")
	if len(prepare) != 1 || prepare[0].Status != "succeeded" || len(implement) != 1 || implement[0].Status != "running" || prepare[0].ID >= implement[0].ID || len(runsAt(f.runs("T-2"), "capture")) != 0 {
		t.Fatal("empty slot did not prepare, implement and hold before capture", f.runs("T-2"))
	}
	close(reviewFinish)
	awaitHeld(f, "T-1", "merge")
	switchBuild(t, f)
	if run := runsAt(f.runs("T-2"), "implement")[0]; run.Status != "interrupted" {
		t.Fatal("held implementation was not recorded for the next engine", run)
	}
}

func caseRebuildWaitDefersJobs(t *testing.T) {
	for _, kind := range []string{"card", "goal-review", "goal-fix", "gate", "paused gate"} {
		t.Run(kind, fixtureBubble(func(t *testing.T) {
			switch kind {
			case "card":
				f, h := newCardFixture(t)
				s := &testSwitch{pending: true}
				f.e.deps.Switch = s
				f.tick()
				if calls, _ := h.snapshot(); f.e.cardSync != nil || calls != "" {
					t.Fatal("replacement wait started card sync", calls)
				}
				s.pending = false
				cardCycle(t, f)
				if calls, _ := h.snapshot(); calls != "issue" {
					t.Fatal("fixture had no eligible card sync", calls)
				}
			case "goal-review", "goal-fix":
				checkRebuildWaitGoal(t, kind == "goal-fix")
			case "gate", "paused gate":
				checkRebuildWaitGate(t, kind == "paused gate")
			}
		}))
	}
}

func checkRebuildWaitGoal(t *testing.T, fix bool) {
	f := newFixture(t, twoReviewTasks(), nil)
	seedMissedTask(f, "T-1", f.base, f.base)
	seedMissedTask(f, "T-2", f.base, f.base)
	s := &testSwitch{}
	f.e.deps.Switch = s
	if fix {
		setGoalFindings(f)
		review := f.provider.scripts["T-3/reviewer"]
		release := make(chan struct{})
		f.provider.set("T-3/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
			select {
			case <-release:
				return review(ctx, req, n)
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		})
		f.until(func() bool { return f.e.goalReview != nil })
		work := readState(t, f).Background
		if want := []workState{{Stage: "goal_review", Run: f.e.goalReview.runID, Since: f.clock.Now().UTC()}}; !reflect.DeepEqual(work, want) {
			t.Fatal("Goal review background observation missing", work)
		}
		s.pending = true
		f.tick()
		if got := readState(t, f).SwitchHeld; len(got) != 0 {
			t.Fatal("running Goal review marked as deferred", got)
		}
		close(release)
		f.waitJobs()
		f.provider.set("T-3/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
			return goalFixedSubmit("fixed\n", true), nil
		})
	}
	s.pending = true
	f.tick()
	if f.e.goalReview != nil || f.e.active[taskKey{"G-1", "T-3"}] != nil || f.task("T-3").Attempt != 0 || len(runsAt(f.runs("T-3"), "prepare")) != 0 {
		t.Fatal("replacement wait admitted Goal review or its fix attempt", f.runs("T-3"))
	}
	if got, want := readState(t, f).SwitchHeld, []string{"G-1/T-3"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Goal review held = %v, want %v", got, want)
	}
	selectExecution(t, f, "task", "stop", "G-1/T-3")
	f.tick()
	if got := readState(t, f).SwitchHeld; len(got) != 0 {
		t.Fatal("deselected Goal review marked held", got)
	}
	selectExecution(t, f, "task", "start", "G-1/T-3")
	want := 0
	if fix {
		want = 1
	}
	if runs := runsAt(f.runs("T-3"), "goal_review"); len(runs) != want {
		t.Fatal("replacement wait created a Goal review run", runs)
	}
	s.pending = false
	f.tick()
	if got := readState(t, f).SwitchHeld; len(got) != 0 {
		t.Fatal("ended replacement wait left held Tasks", got)
	}
	f.waitJobs()
	stage := "goal_review"
	if fix {
		stage = "prepare"
	}
	if len(runsAt(f.runs("T-3"), stage)) != 1 {
		t.Fatal("fixture was not eligible after replacement wait ended", f.runs("T-3"))
	}
}

func checkRebuildWaitGate(t *testing.T, paused bool) {
	f := newFixture(t, twoReviewTasks(), nil)
	selectExecution(t, f, "task", "stop", "G-1/T-2")
	g := waitingGate{make(chan struct{}), make(chan struct{})}
	f.deps.Gate, f.deps.Limits.MaxParallelTasks = g, 1
	f.e = New(f.deps)
	f.tick()
	awaitSignal(t, f.waitCtx, g.entered)
	if err := f.e.Leave(f.ctx); err != nil {
		t.Fatal(err)
	}
	if paused {
		f.transition("T-1", graph.Event{Kind: graph.UserStopped})
	}
	s := &testSwitch{pending: true}
	f.deps.Switch, f.deps.Gate = s, scriptGate{}
	f.e = New(f.deps)
	selectExecution(t, f, "task", "start", "G-1/T-2")
	f.tick()
	awaitHeld(f, "T-2", "implement")
	if f.e.active[taskKey{"G-1", "T-1"}] != nil || len(runsAt(f.runs("T-1"), "gate")) != 1 {
		t.Fatal("replacement wait admitted a gate reentry", f.runs("T-1"))
	}
	if got, want := readState(t, f).SwitchHeld, []string{"G-1/T-1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("gate reentry held = %v, want %v", got, want)
	}
	if len(runsAt(f.runs("T-2"), "prepare")) != 1 || len(runsAt(f.runs("T-2"), "capture")) != 0 {
		t.Fatal("deferred gate displaced a new implementation", f.runs("T-2"))
	}
	if err := f.e.Leave(f.ctx); err != nil {
		t.Fatal(err)
	}
	s.pending = false
	f.e = New(f.deps)
	f.done()
	path, _ := f.e.taskTree(f.task("T-1"), 1)
	var gates int
	for _, run := range runsAt(f.runs("T-1"), "gate") {
		if run.Worktree != path {
			continue
		}
		gates++
		if gates == 2 && run.Status != "succeeded" {
			t.Fatal("deferred gate could not continue", run)
		}
	}
	if gates != 2 {
		t.Fatal("wrong number of candidate gates", f.runs("T-1"))
	}
}

func caseRebuildWaitDesigner(t *testing.T) { synctest.Test(t, bubblecaseRebuildWaitDesigner) }

func bubblecaseRebuildWaitDesigner(t *testing.T) {
	f := newDesignFixture(t, oneTask())
	enableBuild(f)
	reviewEntered, reviewFinish := holdReviewer(f, "T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, reviewEntered)
	commitBuildFile(f, "core/change.go", "new binary\n")
	f.tick()
	awaitBuild(f, f.e.building)
	f.tick()
	requests := make(chan codex.Request, 3)
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		if n == 1 {
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		}
		return designAnswer(req, "continued answer"), nil
	})
	first := queueDesign(t, f, 0, "first discussion")
	f.tick()
	finishDesigner(t, f)
	awaitSignal(t, f.waitCtx, requests)
	second := queueDesign(t, f, first.ChatID, "next discussion")
	f.tick()
	prior := awaitSignal(t, f.waitCtx, requests)
	interrupted := readDesignTurn(t, f, second).RunID
	close(reviewFinish)
	awaitHeld(f, "T-1", "merge")
	head := f.e.switching.head
	switchBuild(t, f)
	if row := readDesignTurn(t, f, second); row.Answer != "" || row.RunID != interrupted {
		t.Fatal("switch did not keep the unfinished turn", row)
	}
	f.deps.Revision, f.deps.Gate = func() string { return head }, scriptGate{}
	f.e = New(f.deps)
	f.tick()
	finishDesigner(t, f)
	next := awaitSignal(t, f.waitCtx, requests)
	checkDesignPrefix(t, next, prior.Items, "# Restart\n")
	if next.CacheKey != prior.CacheKey {
		t.Fatal("replacement started another conversation", prior.CacheKey, next.CacheKey)
	}
	if row := readDesignTurn(t, f, second); row.Answer != "continued answer" || row.RunID == interrupted || row.Error != "" {
		t.Fatal("new engine did not finish the same turn", row)
	}
	f.done()
}

func checkRebuildNextBuild(t *testing.T, outcome string) {
	f := newFixture(t, oneTask(), nil)
	addExecutionGoal(t, f, "G-2", []graph.Task{{ID: "T-2", Touches: []string{"core/second.go"}}}, nil)
	secondStarted, finishSecond := make(chan struct{}), make(chan struct{})
	f.provider.set("T-2/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(secondStarted)
		select {
		case <-finishSecond:
			return writeSubmit("core/second.go", "H2\n"), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	enableBuild(f)
	reviewEntered, reviewFinish := holdReviewer(f, "T-1")
	build := f.e.deps.BuildCommand
	entered := make(chan string, 2)
	finish := []chan struct{}{make(chan struct{}), make(chan struct{})}
	calls := 0
	f.e.deps.BuildCommand = func(ctx context.Context, path string, argv []string, opts gate.Options) (gate.CommandResult, error) {
		if argv[0] != "go" {
			return build(ctx, path, argv, opts)
		}
		i := calls
		calls++
		if i >= len(finish) {
			return gate.CommandResult{}, os.ErrInvalid
		}
		head, _, _ := strings.Cut(strings.TrimPrefix(argv[6], "-X github.com/almightie0214/igor-theora/core/engine.BuildRevision="), " ")
		entered <- head
		select {
		case <-finish[i]:
		case <-ctx.Done():
			return gate.CommandResult{}, ctx.Err()
		}
		if i == 1 && outcome == "failure" {
			return gate.CommandResult{ExitCode: 1}, os.WriteFile(argv[4], []byte("partial H2"), 0700)
		}
		return build(ctx, path, argv, opts)
	}
	f.tick()
	awaitSignal(t, f.waitCtx, reviewEntered)
	awaitSignal(t, f.waitCtx, secondStarted)
	commitBuildFile(f, "core/change.go", "H1\n")
	h1 := f.remoteHead()
	f.tick()
	if got := awaitSignal(t, f.waitCtx, entered); got != h1 {
		t.Fatal("first build used the wrong head", got, h1)
	}
	close(finishSecond)
	awaitAttempt(f, f.e.active[taskKey{"G-2", "T-2"}])
	f.tick()
	h2 := f.remoteHead()
	if task := reviewTask(f, "G-2", "T-2"); task.Status != graph.Done || task.MergedCommit != h2 || h2 == h1 {
		t.Fatal("second Task did not publish H2 during the H1 build", task, h1, h2)
	}
	close(finish[0])
	awaitBuild(f, f.e.building)
	f.tick()
	if got := awaitSignal(t, f.waitCtx, entered); got != h2 || f.e.switching == nil || f.e.switching.head != h1 {
		t.Fatal("H1 completion did not start H2 while waiting", got, h2)
	}
	if body, err := os.ReadFile(f.deps.BinaryPath + ".new"); err != nil || string(body) != h1 {
		t.Fatalf("H2 build changed the H1 candidate: %q %v", body, err)
	}
	close(reviewFinish)
	awaitHeld(f, "T-1", "merge")
	f.tick()
	f.e.LockSwitch()
	safe, err := f.e.CanSwitch(f.ctx)
	f.e.UnlockSwitch()
	if err != nil || safe {
		t.Fatal("H2 build must finish before replacement", safe, err)
	}
	close(finish[1])
	awaitBuild(f, f.e.building)
	switchBuild(t, f)
	checkNextBuildCandidate(f, outcome, h1, h2)
}

func checkNextBuildCandidate(f *fixture, outcome, h1, h2 string) {
	t := f.t
	want := h2
	if outcome == "failure" {
		want = h1
	}
	if body, err := os.ReadFile(f.deps.BinaryPath + ".new"); err != nil || string(body) != want || f.e.switching.head != want || f.e.buildTried != h2 {
		t.Fatalf("wrong replacement candidate: %q want=%s error=%v tried=%s", body, want, err, f.e.buildTried)
	}
	if _, err := os.Stat(f.deps.BinaryPath + ".build"); !os.IsNotExist(err) {
		t.Fatalf("finished build left partial output: %v", err)
	}
}
