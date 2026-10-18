package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestE2EGoalReviewFindingsSurviveRestart(t *testing.T) {
	t.Parallel()
	for _, cut := range []string{"implement", "review"} {
		t.Run(cut, func(t *testing.T) {
			f := newFixture(t, twoReviewTasks(), nil)
			f.deps.Gate = &goalFixGate{failures: 1}
			f.e = New(f.deps)
			blocked := make(chan struct{})
			f.provider.set("goal-review/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					requireText(t, requestText(req), "# Findings", "Check behavior")
					return goalFixedSubmit("first correction\n", true), nil
				}
				if cut == "implement" && n == 1 {
					close(blocked)
					<-ctx.Done()
					return codex.Response{}, ctx.Err()
				}
				return goalFixedSubmit("second correction\n", false), nil
			})
			taskReviews := 0
			f.provider.set("goal-review/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
				if strings.Contains(req.Items[0].Text, "# Goal review") {
					return rejectReview(), nil
				}
				taskReviews++
				requireText(t, req.Items[0].Text, "# Prior findings", "Check behavior", "Needs evidence")
				if cut == "review" && taskReviews == 1 {
					close(blocked)
					<-ctx.Done()
					return codex.Response{}, ctx.Err()
				}
				return passReview(1), nil
			})
			stopped := make(chan error, 1)
			go func() { stopped <- f.e.Run(f.ctx) }()
			awaitSignal(t, blocked)
			f.cancel()
			checkStopped(t, stopped)
			f.ctx, f.cancel = context.WithCancel(context.Background())
			t.Cleanup(f.cancel)
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			a := f.e.continued[taskKey{"g1", "goal-review"}]
			if a == nil || len(a.findings) != 1 || a.findings[0].Summary != "Check behavior" {
				t.Fatalf("restart lost Goal findings: %+v logs=%s", a, f.log.String())
			}
			f.done()
			if f.task("goal-review").Attempt != 1 {
				t.Fatal(f.task("goal-review"))
			}
			if cut == "review" && taskReviews != 2 {
				t.Fatalf("Task review not reopened: %d", taskReviews)
			}
		})
	}
}

func TestRelevantPrepareRestartKeepsSelection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode  string
		calls int
	}{{"changed", 2}, {"off", 2}, {"empty", 1}, {"fresh", 2}} {
		t.Run(tc.mode, func(t *testing.T) {
			mode := tc.mode
			t.Parallel()
			f, a, _ := newJudgeInput(t, "t1")
			if mode == "empty" {
				a.task.Spec, a.task.Touches = "Check behavior", nil
			}
			j := &testJudge{}
			if mode == "empty" {
				j.run = func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
					answers := map[string]float64{}
					for _, q := range qs {
						answers[q.ID] = .1
					}
					return answers, nil
				}
			}
			f.deps.Judge = j
			f.e = New(f.deps)
			first := prepareInterruptedJudge(t, f, a)
			section, lessons, base := a.packet.RelevantFiles, a.lessons, a.base
			if j.calls != tc.calls || first.BaseCommit != base || (section == "") != (mode == "empty") {
				t.Fatalf("initial selection: %+v calls=%d", first, j.calls)
			}
			j.run = func(_ context.Context, qs []codex.JudgeQuestion) (map[string]float64, error) {
				answers := map[string]float64{}
				for _, q := range qs {
					answers[q.ID] = .99
				}
				return answers, nil
			}
			if mode == "off" {
				f.deps.Judge = nil
			}
			f.write(".theora/lessons/digest.md", "<!-- theora-lessons through=99 -->\nChanged digest")
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
			if task := f.task("t1"); task.Attempt != 1 || task.Status != graph.ReadyStatus {
				t.Fatalf("prepare restart did not reset in the same attempt: %+v", task)
			}
			if mode == "fresh" {
				f.commit(map[string]string{"src/f00.go": "package src\nfunc NewDeclaration() {}\n"})
				f.moveMain("HEAD")
				if err := f.git.RemoveWorktree(f.ctx, a.worktree, a.branch); err != nil {
					t.Fatal(err)
				}
			}
			f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
			restarted := f.e.newAttempt(a.task, nil)
			// A later prepare with no selection must not erase the earlier record.
			seedJudgeRun(t, f, restarted, "prepare", 1, "interrupted", `{"base_commit":"unrelated"}`)
			_, second := prepareJudge(t, f, restarted)
			if mode == "fresh" && restarted.base == base {
				t.Fatal("test did not change the worktree base")
			}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				if section != "" {
					requireText(t, requestText(req), section)
				} else if strings.Contains(requestText(req), "# Relevant files") {
					t.Fatal("empty snapshot gained a file section")
				}
				return writeSubmit("src/f00.go", "package src\nfunc Changed() {}\n"), nil
			})
			if err := f.e.stage(f.ctx, restarted, "implement", func() error { return f.e.implement(f.ctx, restarted) }); err != nil {
				t.Fatal(err)
			}
			checkRelevantRestart(t, f, restarted, first, second, section, lessons, j.calls)
		})
	}
}

// Keep the selection note in an interrupted prepare, not a completed execution.
func prepareInterruptedJudge(t *testing.T, f *fixture, a *attemptState) *relevantNote {
	if err := f.e.openStage(f.ctx, a, "prepare"); err != nil {
		t.Fatal(err)
	}
	id := a.runID
	if err := f.e.prepare(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, context.Canceled, ""); err != nil {
		t.Fatal(err)
	}
	events, err := f.db.Events(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return relevantFromEvents(events)
}

func checkRelevantRestart(t *testing.T, f *fixture, a *attemptState, first, second *relevantNote, section, lessons string, calls int) {
	wantCalls := 2
	if first.Selection == "no_targets" {
		wantCalls = 1
	}
	if calls != wantCalls || a.lessons != lessons || a.packet.RelevantFiles != section || !reflect.DeepEqual(first, second) {
		t.Fatalf("restart changed selection: first=%+v second=%+v calls=%d", first, second, calls)
	}
	note, base, err := f.e.relevantRecord(f.ctx, a)
	if err != nil || base != first.BaseCommit || !reflect.DeepEqual(note, first) {
		t.Fatalf("selection/base not retained: %+v %s %v", note, base, err)
	}
	rows, err := f.db.JudgeUsageBy(f.ctx, "")
	if err != nil || rows["g1"].Requests != int64(wantCalls) || rows["g1"].InputTokens != int64(99*wantCalls) {
		t.Fatalf("restart added judge usage: %v %v", rows, err)
	}
}

func TestGoalReviewPacketListsTaskRanges(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"base.txt"}}, {ID: "t2", Touches: []string{"base.txt"}}}, []graph.Edge{{From: "t1", To: "t2"}})
	// Keep t2 out of admission until the other Goal has merged, regardless of sorting.
	f.transition("t2", graph.Event{Kind: graph.Close, Reason: "wait for interleaved edit"})
	f.deps.Limits.MaxParallelTasks = 1
	f.e = New(f.deps)
	other := graph.Goal{ID: "other", Title: "Other", Spec: "Other Goal", Issue: 10}
	if err := f.db.AddGoal(f.ctx, other, []graph.Task{{GoalID: "other", ID: "t15", Title: "Other edit", Spec: "Other edit", Touches: []string{"base.txt"}, Status: graph.Pending}}, []graph.Edge{{GoalID: "other", FromGoal: "g1", From: "t1", To: "t15"}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"t1", "t15", "t2"} {
		id := id
		f.provider.set(id+"/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
			return writeSubmit("base.txt", id+"\n"), nil
		})
	}
	var packet string
	f.provider.set("goal-review/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet = req.Items[0].Text
		return passReview(), nil
	})
	f.until(func() bool {
		task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "other", ID: "t15"})
		if err != nil {
			t.Fatal(err)
		}
		return task.Status == graph.Done
	})
	f.transition("t2", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	f.done()
	var spans []mergeResult
	for _, id := range []string{"t1", "t2"} {
		run := runsAt(f.runs(id), "merge")[0]
		var value mergeResult
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			t.Fatal(err)
		}
		spans = append(spans, value)
		requireText(t, packet, id+" "+value.ExpectedOld+".."+value.New, "base.txt")
	}
	middle, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "other", ID: "t15"})
	if err != nil || middle.Status != graph.Done || spans[1].ExpectedOld != middle.MergedCommit || spans[0].New == spans[1].ExpectedOld {
		t.Fatalf("not interleaved: %+v %+v %v", spans, middle, err)
	}
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil {
		t.Fatal(err)
	}
	_, ranges, err := f.e.goalReviewPacket(f.ctx, goal, f.task("goal-review").MergedCommit)
	if err != nil || len(ranges) != 2 || ranges[0].To != spans[0].New || ranges[1].From != spans[1].ExpectedOld {
		t.Fatalf("tool authorization: %+v %v", ranges, err)
	}
	if strings.Contains(packet, "t15 ") {
		t.Fatal("other Goal is in review scope")
	}
}

func TestGoalReviewStopRace(t *testing.T) {
	t.Parallel()
	t.Run("late pass", testGoalReviewLatePass)
	t.Run("completion during collection", testGoalReviewCollectPass)
	t.Run("pass before reset", testGoalReviewResetPass)
	for _, mode := range []string{"after-pause", "new-engine", "immediate", "findings"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			testGoalReviewRestart(t, mode)
		})
	}
}

func testGoalReviewRestart(t *testing.T, mode string) {
	f := newFixture(t, twoReviewTasks(), nil)
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	entered, cancelled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	f.provider.set("goal-review/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if strings.Contains(requestText(req), "# Goal review") {
			if n == 0 {
				close(entered)
				<-ctx.Done()
				close(cancelled)
				<-release
				return codex.Response{}, ctx.Err()
			}
			if mode == "findings" {
				return rejectReview(), nil
			}
			return passReview(), nil
		}
		requireText(t, requestText(req), "# Prior findings", "Check behavior")
		return passReview(1), nil
	})
	f.provider.set("goal-review/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "# Findings", "Check behavior")
		return goalFixedSubmit("Goal corrected after restart\n", true), nil
	})
	f.until(func() bool { return f.provider.count("goal-review/reviewer") == 1 })
	awaitSignal(t, entered)
	selectExecution(t, f, "task", "stop", "g1/goal-review")
	f.tick()
	awaitSignal(t, cancelled)
	if mode == "immediate" {
		selectExecution(t, f, "task", "start", "g1/goal-review")
		f.tick()
		if f.provider.count("goal-review/reviewer") != 1 || f.e.goalReview == nil {
			t.Fatal("restart overlapped the old review")
		}
	}
	close(release)
	if mode != "immediate" {
		f.until(func() bool { return f.task("goal-review").Status == graph.Paused && f.e.goalReview == nil })
		if mode == "new-engine" {
			f.cancel()
			f.waitJobs()
			f.ctx, f.cancel = context.WithCancel(context.Background())
			t.Cleanup(f.cancel)
			f.e = New(f.deps)
			if err := f.e.Reset(f.ctx); err != nil {
				t.Fatal(err)
			}
		}
		selectExecution(t, f, "task", "start", "g1/goal-review")
	}
	f.done()
	checkGoalReviewRestart(t, f, mode == "findings")
}

func checkGoalReviewRestart(t *testing.T, f *fixture, fix bool) {
	task := f.task("goal-review")
	runs := f.runs(task.ID)
	wantAttempt, wantImplement := 0, 0
	if fix {
		wantAttempt, wantImplement = 1, 1
	}
	if task.Attempt != wantAttempt || f.provider.count("goal-review/implementer") != wantImplement || len(runsAt(runs, "goal_review")) != 2 {
		t.Fatalf("wrong review restart path: %+v %+v", task, runs)
	}
	if !fix {
		if len(runs) != 2 || runs[0].Status != "interrupted" || runs[1].Status != "succeeded" {
			t.Fatalf("review-only restart made attempt stages: %+v", runs)
		}
		path, _ := f.e.taskTree(task, 1)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("implementation worktree created: %v", err)
		}
	}
	state, err := f.db.TaskExecution(f.ctx, ref(task))
	if err != nil || !state.Selected || state.Generation != 3 {
		t.Fatalf("late stop overwrote latest start: %+v %v", state, err)
	}
}

type goalReviewStopGit struct {
	Git
	entered, release chan struct{}
	fail             bool
}

func (g goalReviewStopGit) RemoveWorktree(ctx context.Context, path, branch string) error {
	if filepath.Base(path) == "release" {
		close(g.entered)
		select {
		case <-g.release:
		case <-ctx.Done():
			return ctx.Err()
		}
		if g.fail {
			return context.DeadlineExceeded
		}
	}
	return g.Git.RemoveWorktree(ctx, path, branch)
}

func testGoalReviewLatePass(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	g := goalReviewStopGit{Git: f.git, entered: make(chan struct{}), release: make(chan struct{})}
	f.e.deps.Git = g
	t.Cleanup(func() {
		select {
		case <-g.release:
		default:
			close(g.release)
		}
	})
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	f.until(func() bool { return len(runsAt(f.runs("goal-review"), "goal_review")) == 1 })
	awaitSignal(t, g.entered)
	selectExecution(t, f, "task", "stop", "g1/goal-review")
	f.tick()
	if task := f.task("goal-review"); task.Status != graph.Done || task.Attempt != 0 || task.MergedCommit != f.remoteHead() {
		t.Fatalf("durable PASS lost to stop: %+v", task)
	}
	if f.e.goalReview == nil {
		t.Fatal("released the review slot before snapshot cleanup")
	}
	close(g.release)
	f.until(func() bool { return f.e.goalReview == nil })
	if runs := f.runs("goal-review"); len(runs) != 1 || runs[0].Status != "succeeded" {
		t.Fatalf("PASS rerun or implementation started: %+v", runs)
	}
}

func testGoalReviewCollectPass(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	entered, release := make(chan struct{}), make(chan struct{})
	f.provider.set("goal-review/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-release:
			return passReview(), nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.until(func() bool { return f.provider.count("goal-review/reviewer") == 1 })
	awaitSignal(t, entered)
	j := f.e.goalReview
	poll, first := j.poll, true
	j.poll = func() error {
		err := poll()
		if first {
			first = false
			selectExecution(t, f, "task", "stop", "g1/goal-review")
			close(release)
			select {
			case doneErr := <-j.done:
				j.done <- doneErr
			case <-time.After(30 * time.Second):
				t.Fatal("review did not finish during collection")
			}
		}
		return err
	}
	f.tick()
	if task := f.task("goal-review"); task.Status != graph.Done || task.Attempt != 0 || f.e.goalReview != nil {
		t.Fatalf("completion lost between poll and join: %+v", task)
	}
}

func testGoalReviewResetPass(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	g := goalReviewStopGit{Git: f.git, entered: make(chan struct{}), release: make(chan struct{})}
	f.e.deps.Git = g
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	f.until(func() bool { return len(runsAt(f.runs("goal-review"), "goal_review")) == 1 })
	awaitSignal(t, g.entered)
	selectExecution(t, f, "task", "stop", "g1/goal-review")
	f.cancel() // No tick gets to collect the saved PASS before process replacement.
	close(g.release)
	f.waitJobs()
	if f.task("goal-review").Status != graph.ReadyStatus {
		t.Fatal("fixture already applied PASS")
	}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if task := f.task("goal-review"); task.Status != graph.Done || task.Attempt != 0 || len(f.runs(task.ID)) != 1 {
		t.Fatalf("unselected durable PASS lost on reset: %+v", task)
	}
}

func TestGoalReviewStopBeforePoll(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"collect", "reset"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			testGoalReviewStopBeforePoll(t, mode)
		})
	}
}

func testGoalReviewStopBeforePoll(t *testing.T, mode string) {
	f := newFixture(t, twoReviewTasks(), nil)
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	entered := make(chan struct{})
	f.provider.set("goal-review/reviewer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			return passReview(), nil
		}
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.until(func() bool { return f.provider.count("goal-review/reviewer") == 1 })
	awaitSignal(t, entered)
	j := f.e.goalReview
	selectExecution(t, f, "task", "stop", "g1/goal-review")
	f.cancel() // Parent exits before any poll can observe the saved stop.
	f.waitJobs()
	j.mu.Lock()
	stopped := j.userStop
	j.mu.Unlock()
	if stopped {
		t.Fatal("fixture already polled the stop")
	}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	if task := f.task("goal-review"); task.Status != graph.ReadyStatus || task.Attempt != 0 {
		t.Fatalf("fixture already finalized interruption: %+v", task)
	}
	path := filepath.Join(f.dir, ".theora", "worktrees", "release")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("worker did not finish snapshot cleanup: %v", err)
	}
	if mode == "reset" {
		f.e = New(f.deps)
		if err := f.e.Reset(f.ctx); err != nil {
			t.Fatal(err)
		}
	} else {
		f.tick() // Last collection after the old parent has been cancelled.
	}
	runs := f.runs("goal-review")
	if task := f.task("goal-review"); task.Status != graph.Paused || task.Attempt != 0 || len(runs) != 1 || runs[0].Status != "interrupted" {
		t.Fatalf("saved stop lost after parent exit: %+v %+v", task, runs)
	}
	state, err := f.db.TaskExecution(f.ctx, graph.TaskRef{GoalID: "g1", ID: "goal-review"})
	if err != nil || state.Selected || state.Generation != 2 {
		t.Fatalf("finalization changed stop selection: %+v %v", state, err)
	}
	selectExecution(t, f, "task", "start", "g1/goal-review")
	f.done()
	checkGoalReviewRestart(t, f, false)
}

func TestGoalReviewStopCleanupFailure(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	activateExecution(t, f)
	selectExecution(t, f, "project", "start", "")
	entered := make(chan struct{})
	f.provider.set("goal-review/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.until(func() bool { return f.provider.count("goal-review/reviewer") == 1 })
	awaitSignal(t, entered)
	g := goalReviewStopGit{Git: f.git, entered: make(chan struct{}), release: make(chan struct{}), fail: true}
	f.e.deps.Git = g
	selectExecution(t, f, "task", "stop", "g1/goal-review")
	f.tick()
	awaitSignal(t, g.entered)
	if f.task("goal-review").Status != graph.ReadyStatus {
		t.Fatal("paused before cleanup finished")
	}
	close(g.release)
	f.waitJobs()
	if err := f.e.Tick(f.ctx); err != context.DeadlineExceeded {
		t.Fatalf("cleanup error lost: %v", err)
	}
	run := runsAt(f.runs("goal-review"), "goal_review")[0]
	if f.task("goal-review").Status != graph.ReadyStatus || f.e.goalReview == nil || run.Status != "running" {
		t.Fatalf("cleanup failure claimed pause or lost ownership: %+v", run)
	}
	path := filepath.Join(f.dir, ".theora", "worktrees", "release")
	if _, err := os.Stat(path); err != nil {
		t.Fatal("cleanup failure lost snapshot", err)
	}
	// A new engine can retry cleanup and finish the unselected open review.
	f.cancel()
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	run = runsAt(f.runs("goal-review"), "goal_review")[0]
	if f.task("goal-review").Status != graph.Paused || f.task("goal-review").Attempt != 0 || run.Status != "interrupted" {
		t.Fatalf("reset did not finish interrupted stop: %+v", run)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("reset did not clean snapshot: %v", err)
	}
}
