package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func prerequisiteFixture(t *testing.T) *fixture {
	f := newFixture(t, controlTasks("T-1", "T-2", "T-3"), nil)
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "G-1/T-1")
	return f
}

func addPrerequisite(t *testing.T, f *fixture) {
	t.Helper()
	_, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"G-1","update":[{"id":"T-1","add_deps":["T-2"]}]}`), "human")
	designOK(t, err)
}

func landPrerequisite(t *testing.T, f *fixture, commit string) {
	t.Helper()
	if f.task("T-2").Status == graph.Pending {
		f.transition("T-2", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	}
	f.transition("T-2", graph.Event{Kind: graph.AttemptStarted})
	f.transition("T-2", graph.Event{Kind: graph.AttemptMerged, Commit: commit})
	f.moveMain(commit)
}

func assertPrerequisiteRestart(t *testing.T, f *fixture, attempt int, status graph.Status) {
	t.Helper()
	if task := f.task("T-1"); task.Attempt != attempt || task.Status != status {
		t.Fatalf("prerequisite restart: %+v; %s", task, f.log.String())
	}
	open, err := f.db.OpenRuns(f.ctx, ref(f.task("T-1")))
	designOK(t, err)
	if len(open) != 0 || f.e.active[taskKey{"G-1", "T-1"}] != nil {
		t.Fatal("restart retained open work", open)
	}
}

func casePrerequisiteStages(t *testing.T) {
	t.Parallel()
	t.Run("child join", prerequisiteChildJoin)
	t.Run("failure choice", prerequisiteFailureChoice)
	t.Run("restart before writer", parallelFixtureBubble(prerequisiteRestartGap))
	t.Run("paused", prerequisitePaused)
	t.Run("fix round", parallelFixtureBubble(prerequisiteFixRound))
	t.Run("conflict round", parallelFixtureBubble(prerequisiteConflictRound))
	t.Run("included base cache", parallelFixtureBubble(prerequisiteIncludedBase))
	t.Run("definition changed without prerequisites", parallelFixtureBubble(prerequisiteNoEdges))
	t.Run("edge before advice", parallelFixtureBubble(prerequisiteBeforeAdvice))
	t.Run("choice saved before cancellation", prerequisiteChoiceWins)
	t.Run("exhausted source before cancellation", parallelFixtureBubble(prerequisiteExhaustedRace))
	t.Run("failureChoice cancellation after root write", parallelFixtureBubble(prerequisiteFailureReturnRace))
	t.Run("published merge", parallelFixtureBubble(prerequisitePublished))
	t.Run("refusal before cancellation", prerequisiteChoiceRefusal)
	t.Run("attempt moved before split writer", parallelFixtureBubble(prerequisiteMovedChoice))
	for _, stage := range []string{"prepare", "implement", "capture", "review", "gate", "merge"} {
		t.Run(stage, parallelFixtureBubble(func(t *testing.T) {
			f := prerequisiteFixture(t)
			entered := prerequisiteStage(t, f, stage)
			before, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
			designOK(t, err)
			f.tick()
			awaitSignal(t, f.waitCtx, entered)
			j := f.e.active[taskKey{"G-1", "T-1"}]
			addPrerequisite(t, f)
			f.tick()
			awaitAttempt(f, j)
			f.tick()
			assertPrerequisiteRestart(t, f, 2, graph.Pending)
			awaitAttempt(f, j) // Collection has consumed the old job's done value.
			after, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
			designOK(t, err)
			if before.Selected != after.Selected || before.Generation != after.Generation {
				t.Fatal("restart changed selection", before, after)
			}
			assertPrerequisiteNoChoice(t, f)
			// A fresh engine must still begin from prepare with the landed base.
			f.e = New(f.deps)
			f.tick()
			assertPrerequisiteRestart(t, f, 2, graph.Pending)
			next := f.commit(map[string]string{"wait.txt": "landed\n", "theora.gate.json": gateFile(gateArgs("pass"))})
			landPrerequisite(t, f, next)
			fresh, release := holdControlTask(f, "T-1")
			f.tick()
			awaitSignal(t, f.waitCtx, fresh)
			prepares := runsAt(f.runs("T-1"), "prepare")
			last := prepares[len(prepares)-1]
			if last.Attempt != 2 || last.Round != 1 || resumeBase(last) != next || last.Worktree == prepares[0].Worktree {
				t.Fatal("restart reused attempt base or worktree", prepares)
			}
			j = f.e.active[taskKey{"G-1", "T-1"}]
			release <- struct{}{}
			awaitAttempt(f, j)
			f.until(func() bool { return f.task("T-1").Status == graph.Done })
		}))
	}
}

func prerequisiteStage(t *testing.T, f *fixture, stage string) <-chan struct{} {
	if stage != "prepare" && stage != "capture" {
		return stopStage(t, f, stage)
	}
	h := &prerequisiteHold{stage: stage, entered: make(chan struct{})}
	f.e.deps.Git = &prerequisiteGit{Git: f.git, hold: h}
	return h.entered
}

type prerequisiteHold struct {
	mu      sync.Mutex
	stage   string
	entered chan struct{}
	release <-chan struct{}
	used    bool
}

func (h *prerequisiteHold) wait(ctx context.Context, stage string) error {
	h.mu.Lock()
	first := !h.used && h.stage == stage
	if first {
		h.used = true
	}
	h.mu.Unlock()
	if !first {
		return nil
	}
	close(h.entered)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-h.release:
		return nil
	}
}

type prerequisiteGit struct {
	Git
	hold *prerequisiteHold
}

func (g *prerequisiteGit) Bind(ctx context.Context, branch string) (Git, error) {
	bound, err := g.Git.Bind(ctx, branch)
	return &prerequisiteGit{Git: bound, hold: g.hold}, err
}

func (g *prerequisiteGit) AddWorktree(ctx context.Context, path, branch, base string) error {
	if strings.Contains(branch, "/T-1/") {
		if err := g.hold.wait(ctx, "prepare"); err != nil {
			return err
		}
	}
	return g.Git.AddWorktree(ctx, path, branch, base)
}

func (g *prerequisiteGit) Capture(ctx context.Context, path string, msg gitops.Message) (string, error) {
	if strings.Contains(path, "G-1--T-1--") {
		if err := g.hold.wait(ctx, "capture"); err != nil {
			return "", err
		}
	}
	return g.Git.Capture(ctx, path, msg)
}

func casePrerequisiteLandingRace(t *testing.T) {
	t.Parallel()
	for _, timing := range []string{"before tick", "during join"} {
		t.Run(timing, parallelFixtureBubble(func(t *testing.T) {
			f := prerequisiteFixture(t)
			entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			f.provider.set("T-1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				close(entered)
				<-ctx.Done()
				close(canceled)
				<-release
				return codex.Response{}, ctx.Err()
			})
			f.tick()
			awaitSignal(t, f.waitCtx, entered)
			j := f.e.active[taskKey{"G-1", "T-1"}]
			addPrerequisite(t, f)
			next := f.commit(map[string]string{"wait.txt": "new prerequisite\n"})
			if timing == "before tick" {
				landPrerequisite(t, f, next)
			}
			f.tick()
			awaitSignal(t, f.waitCtx, canceled)
			if timing == "during join" {
				landPrerequisite(t, f, next)
			}
			close(release)
			awaitAttempt(f, j)
			// Collection without admission exposes the ready transition.
			designOK(t, f.e.collect(f.ctx))
			assertPrerequisiteRestart(t, f, 2, graph.ReadyStatus)
			assertPrerequisiteNoChoice(t, f)
		}))
	}
}

func casePrerequisitePrepare(t *testing.T) {
	t.Parallel()
	for _, included := range []bool{false, true} {
		t.Run(fmt.Sprint(included), parallelFixtureBubble(func(t *testing.T) {
			f := prerequisiteFixture(t)
			next := f.commit(map[string]string{"wait.txt": "landed\n"})
			if included {
				f.moveMain(next)
			}
			release := make(chan struct{})
			h := &prerequisiteHold{stage: "prepare", entered: make(chan struct{}), release: release}
			f.e.deps.Git = &prerequisiteGit{Git: f.git, hold: h}
			entered, _ := holdControlTask(f, "T-1")
			f.tick()
			awaitSignal(t, f.waitCtx, h.entered)
			j := f.e.active[taskKey{"G-1", "T-1"}]
			landPrerequisite(t, f, next)
			addPrerequisite(t, f)
			f.tick()
			if j.restartStop {
				t.Fatal("done prerequisite canceled unfinished prepare")
			}
			close(release)
			awaitSignal(t, f.waitCtx, entered)
			f.tick()
			if included {
				if j.restartStop || f.task("T-1").Attempt != 1 {
					t.Fatal("included base canceled")
				}
			} else {
				awaitAttempt(f, j)
				designOK(t, f.e.collect(f.ctx))
				assertPrerequisiteRestart(t, f, 2, graph.ReadyStatus)
			}
		}))
	}
}

func casePrerequisiteStopSelection(t *testing.T) {
	t.Parallel()
	for _, startAgain := range []bool{false, true} {
		t.Run(fmt.Sprint(startAgain), parallelFixtureBubble(func(t *testing.T) {
			f := prerequisiteFixture(t)
			book := &slotBook{limit: 1}
			f.e.deps.Slots = book
			entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			f.provider.set("T-1/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				close(entered)
				<-ctx.Done()
				close(canceled)
				<-release
				return codex.Response{}, ctx.Err()
			})
			f.tick()
			awaitSignal(t, f.waitCtx, entered)
			j := f.e.active[taskKey{"G-1", "T-1"}]
			addPrerequisite(t, f)
			f.tick()
			awaitSignal(t, f.waitCtx, canceled)
			selectExecution(t, f, "task", "stop", "G-1/T-1")
			if startAgain {
				selectExecution(t, f, "task", "start", "G-1/T-1")
			}
			state, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
			designOK(t, err)
			f.tick()
			if f.e.active[taskKey{"G-1", "T-1"}] != j || book.count() != 1 || f.task("T-1").Status != graph.Running {
				t.Fatal("released worker occupancy before join")
			}
			close(release)
			awaitAttempt(f, j)
			designOK(t, f.e.collect(f.ctx))
			want, attempt := graph.Paused, 1
			if startAgain {
				want, attempt = graph.ReadyStatus, 2
			}
			assertPrerequisiteRestart(t, f, attempt, want)
			after, err := f.db.TaskExecution(f.ctx, ref(f.task("T-1")))
			designOK(t, err)
			if state.Selected != after.Selected || state.Generation != after.Generation || book.count() != 0 {
				t.Fatal("cleanup overwrote latest selection", state, after)
			}
			if !startAgain && f.task("T-1").PauseReason != graph.UserStop {
				t.Fatal("user stop not preserved")
			}
		}))
	}
}

func assertPrerequisiteNoChoice(t *testing.T, f *fixture) {
	t.Helper()
	for _, run := range f.runs("T-1") {
		events, err := f.db.Events(f.ctx, run.ID)
		designOK(t, err)
		if countAttemptAdvice(t, f, run.ID, false) != 0 || countAttemptNotes(events, "model_turn") != 0 || countAttemptNotes(events, "failure_choice") != 0 {
			t.Fatal("prerequisite restart wrote a failure choice", events)
		}
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 0 {
		t.Fatal("prerequisite restart notified failure", notices)
	}
}

func prerequisiteExhaustedRace(t *testing.T) {
	f := prerequisiteFixture(t)
	designOK(t, f.e.Reset(f.ctx))
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	source := openCaptureFailure(t, f)
	_, err := f.db.RecordAttemptAdvice(f.ctx, ref(f.task("T-1")), source, f.clock.Now())
	designOK(t, err)
	entered, release := make(chan struct{}), make(chan struct{})
	f.e.beforeAttempt = func() { close(entered); <-release }
	designOK(t, f.e.start(f.ctx, ref(f.task("T-1"))))
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	addPrerequisite(t, f)
	f.tick()
	close(release)
	awaitAttempt(f, j)
	f.tick()
	assertPrerequisiteRestart(t, f, 2, graph.Pending)
	if countAttemptAdvice(t, f, source, true) != 0 {
		t.Fatal("canceled source applied")
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 0 {
		t.Fatal("canceled source emitted failure notice", notices)
	}
}

func prerequisiteChoiceWins(t *testing.T) {
	for _, verdict := range []string{"retry", "split"} {
		t.Run(verdict, parallelFixtureBubble(func(t *testing.T) {
			var f *fixture
			var source int64
			wantAttempt := 2
			if verdict == "split" {
				wantAttempt = 3
				f, _, source = splitRetryFixture(t, "id corrected")
				_, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"G-1","add":[{"title":"Wait","spec":"prerequisite","touches":["wait.txt"]}]}`), "human")
				designOK(t, err)
				selectExecution(t, f, "task", "stop", "G-1/T-2")
				f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
					return response(attemptAdviceReply(flowRequestID(req), "split")), nil
				})
			} else {
				f = prerequisiteFixture(t)
				designOK(t, f.e.Reset(f.ctx))
				_, source = returnSource(t, f)
				_, err := f.db.RecordAttemptAdvice(f.ctx, ref(f.task("T-1")), source, f.clock.Now())
				designOK(t, err)
			}
			designOK(t, f.e.start(f.ctx, ref(f.task("T-1"))))
			j := f.e.active[taskKey{"G-1", "T-1"}]
			awaitAttempt(f, j)
			if countAttemptAdvice(t, f, source, true) != 1 {
				t.Fatal("fixture did not save choice first")
			}
			addPrerequisite(t, f)
			f.tick()
			assertPrerequisiteRestart(t, f, wantAttempt, graph.Pending)
			if countAttemptAdvice(t, f, source, true) != 1 {
				t.Fatal("collection changed applied choice")
			}
			notices, err := f.db.FailureChoiceNotices(f.ctx)
			designOK(t, err)
			wantNotices := 1
			if verdict == "split" {
				wantNotices = 3
			}
			if len(notices) != wantNotices || notices[len(notices)-1].Choice != map[string]string{"retry": "continue", "split": "split"}[verdict] {
				t.Fatal("saved choice was overwritten", notices)
			}
		}))
	}
}

func prerequisiteIncludedBase(t *testing.T) {
	f := prerequisiteFixture(t)
	landPrerequisite(t, f, f.base)
	entered, _ := holdControlTask(f, "T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	before := len(f.calls("IsAncestor"))
	addPrerequisite(t, f)
	for i := 0; i < 3; i++ {
		f.tick()
	}
	if j.restartStop || f.e.active[taskKey{"G-1", "T-1"}] != j || f.task("T-1").Attempt != 1 {
		t.Fatal("included prerequisite ended attempt")
	}
	if calls := f.calls("IsAncestor"); len(calls) != before+1 {
		t.Fatal("unchanged ancestry queried repeatedly", calls[before:])
	}
}

func prerequisiteNoEdges(t *testing.T) {
	f := prerequisiteFixture(t)
	designOK(t, f.e.Reset(f.ctx))
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	source := openCaptureFailure(t, f)
	_, err := f.db.RecordAttemptAdvice(f.ctx, ref(f.task("T-1")), source, f.clock.Now())
	designOK(t, err)
	entered, release := make(chan struct{}), make(chan struct{})
	f.e.beforeAttempt = func() { close(entered); <-release }
	designOK(t, f.e.start(f.ctx, ref(f.task("T-1"))))
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	_, err = f.db.UpdateGoal(f.ctx, []byte(`{"id":"G-1","goal":{"spec":"updated goal","design":"updated design"}}`), "human")
	designOK(t, err)
	f.tick()
	if j.restartStop || f.e.active[taskKey{"G-1", "T-1"}] != j || f.task("T-1").Attempt != 1 {
		t.Fatal("definition-only change stopped an edgeless task")
	}
	close(release)
	awaitAttempt(f, j)
}

func prerequisiteBeforeAdvice(t *testing.T) {
	f := prerequisiteFixture(t)
	designOK(t, f.e.Reset(f.ctx))
	a, first := returnSource(t, f)
	a.choiceSource = first
	designOK(t, f.e.returnAttempt(f.ctx, a).err)
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	second := openCaptureFailure(t, f)
	a2 := f.e.newAttempt(f.task("T-1"), nil)
	a2.choiceSource = second
	designOK(t, f.e.returnAttempt(f.ctx, a2).err)
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	third := openCaptureFailure(t, f)
	landPrerequisite(t, f, f.base)
	addPrerequisite(t, f)
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Write a smaller prerequisite. ", 180))
	f.write(".theora/roles/advisor/tools.md", "End with submit_advice.")
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(laneTerminal("submit")), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	designOK(t, f.e.start(f.ctx, ref(f.task("T-1"))))
	j := f.e.active[taskKey{"G-1", "T-1"}]
	awaitAttempt(f, j)
	designOK(t, f.e.collect(f.ctx))
	if task := f.task("T-1"); task.Status != graph.Pending || task.Attempt != 3 {
		t.Fatal("current-definition split was canceled", task)
	}
	captures := runsAt(f.runs("T-1"), "capture")
	last := captures[len(captures)-1]
	if countAttemptAdvice(t, f, last.ID, true) != 1 || countAttemptAdvice(t, f, third, false) != 0 {
		t.Fatal("new definition judgment not applied to the resumed exhausted source", captures)
	}
}

func prerequisiteConflictRound(t *testing.T) {
	f := prerequisiteFixture(t)
	_, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"G-1","update":[{"id":"T-1","allowed":["t1.txt","base.txt"]}]}`), "human")
	designOK(t, err)
	entered := make(chan struct{})
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			next := f.commit(map[string]string{"base.txt": "concurrent upstream"})
			f.moveMain(next)
		}
		return passReview(), nil
	})
	f.provider.set("T-1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("base.txt", "candidate change"), nil
		}
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	merges := runsAt(f.runs("T-1"), "merge")
	if len(merges) != 1 || merges[0].Failure != graph.MergeConflict {
		t.Fatal("did not reach conflict round", merges)
	}
	next := f.commit(map[string]string{"wait.txt": "landed during conflict"})
	landPrerequisite(t, f, next)
	addPrerequisite(t, f)
	f.tick()
	awaitAttempt(f, j)
	designOK(t, f.e.collect(f.ctx))
	assertPrerequisiteRestart(t, f, 2, graph.ReadyStatus)
}

func prerequisiteChildJoin(t *testing.T) {
	for _, child := range []string{"lane", "advisor"} {
		t.Run(child, parallelFixtureBubble(func(t *testing.T) {
			f := prerequisiteFixture(t)
			f.write(".theora/roles/advisor/agent.md", strings.Repeat("Read the question and answer. ", 180))
			f.write(".theora/roles/advisor/tools.md", "End with submit_advice.")
			_, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"G-1","update":[{"id":"T-1","allowed":["t1.txt","left.txt"]},{"id":"T-3","touches":["t1.txt"],"allowed":["t1.txt"]}]}`), "human")
			designOK(t, err)
			book := &slotBook{limit: 2}
			f.e.deps.Slots = book
			entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			block := func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				close(entered)
				<-ctx.Done()
				close(canceled)
				<-release
				return codex.Response{}, ctx.Err()
			}
			f.provider.set("T-1/reviewer", block)
			f.provider.set("T-1/implementer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
				if laneRequestIndex(req) > 0 {
					return block(ctx, req, n)
				}
				if n == 0 {
					if child == "lane" {
						return response(toolCall("delegate", map[string]any{"lanes": []agent.Lane{{Paths: []string{"left.txt"}, Brief: "Implement left"}}})), nil
					}
					return response(toolCall("ask_reviewer", map[string]any{"question": "Check a prerequisite"})), nil
				}
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			})
			f.tick()
			awaitSignal(t, f.waitCtx, entered)
			j := f.e.active[taskKey{"G-1", "T-1"}]
			parent := runsAt(f.runs("T-1"), "implement")[0]
			if rows := laneRows(t, f, parent.ID); len(rows) != 1 || rows[0].Status != "running" {
				t.Fatal("child did not open", rows)
			}
			addPrerequisite(t, f)
			selectExecution(t, f, "task", "start", "G-1/T-3")
			f.tick()
			awaitSignal(t, f.waitCtx, canceled)
			f.tick()
			if book.count() != 1 || f.e.active[taskKey{"G-1", "T-1"}] != j || f.e.active[taskKey{"G-1", "T-3"}] != nil || f.task("T-1").Status != graph.Running {
				t.Fatal("child join released slot or touches")
			}
			close(release)
			awaitAttempt(f, j)
			designOK(t, f.e.collect(f.ctx))
			assertPrerequisiteRestart(t, f, 2, graph.ReadyStatus)
			if rows := laneRows(t, f, parent.ID); len(rows) != 1 || rows[0].Status != "interrupted" {
				t.Fatal("child not closed", rows)
			}
		}))
	}
}

func prerequisiteRestartGap(t *testing.T) {
	f := prerequisiteFixture(t)
	entered, _ := holdControlTask(f, "T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	addPrerequisite(t, f)
	f.tick()
	awaitAttempt(f, j)
	if f.task("T-1").Attempt != 1 || f.task("T-1").Status != graph.Running {
		t.Fatal("fixture passed final writer")
	}
	// Drop only joined in-memory work: reset must derive the same stop from persisted base.
	f.e = New(f.deps)
	f.tick()
	assertPrerequisiteRestart(t, f, 2, graph.Pending)
	assertPrerequisiteNoChoice(t, f)
}

func prerequisiteFixRound(t *testing.T) {
	f := prerequisiteFixture(t)
	entered := make(chan struct{})
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(1), nil
	})
	f.provider.set("T-1/implementer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "round one"), nil
		}
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	impl := runsAt(f.runs("T-1"), "implement")
	if len(impl) != 2 || impl[1].Round != 2 || impl[1].Worktree != impl[0].Worktree {
		t.Fatal("not a fix round", impl)
	}
	next := f.commit(map[string]string{"wait.txt": "after prepare"})
	landPrerequisite(t, f, next)
	addPrerequisite(t, f)
	f.tick()
	awaitAttempt(f, j)
	designOK(t, f.e.collect(f.ctx))
	assertPrerequisiteRestart(t, f, 2, graph.ReadyStatus)
	fresh, _ := holdControlTask(f, "T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, fresh)
	prepare := runsAt(f.runs("T-1"), "prepare")
	if len(prepare) != 2 || resumeBase(prepare[1]) != next || prepare[1].Attempt != 2 || prepare[1].Round != 1 {
		t.Fatal("fix round lost base lineage", prepare)
	}
}

func prerequisitePublished(t *testing.T) {
	f := prerequisiteFixture(t)
	g := &taskStopGit{Git: f.git, entered: make(chan struct{}), publish: true}
	f.e.deps.Git = g
	f.tick()
	awaitSignal(t, f.waitCtx, g.entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	addPrerequisite(t, f)
	f.tick()
	awaitAttempt(f, j)
	f.tick()
	if task := f.task("T-1"); task.Status != graph.Done || task.Attempt != 1 || task.MergedCommit == "" {
		t.Fatal("published merge restarted", task)
	}
	if g.calls != 1 {
		t.Fatal("published twice", g.calls)
	}
}

func prerequisitePaused(t *testing.T) {
	for _, reason := range []string{graph.UserStop, graph.AnswerWait} {
		t.Run(string(reason), parallelFixtureBubble(func(t *testing.T) {
			f := prerequisiteFixture(t)
			entered := make(chan time.Duration, 10)
			if reason == graph.AnswerWait {
				f.e.deps.Clock = answerClock{f.clock, entered}
				seedHumanHistory(t, f)
				f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
					if err := seedHumanQuestion(f, req.RunID); err != nil {
						return codex.Response{}, err
					}
					return response(toolCall("wait_answer", map[string]any{})), nil
				})
				f.tick()
				awaitSignal(t, f.waitCtx, entered)
				f.clock.advance(20 * time.Minute)
			} else {
				ready, _ := holdControlTask(f, "T-1")
				f.tick()
				awaitSignal(t, f.waitCtx, ready)
				selectExecution(t, f, "task", "stop", "G-1/T-1")
				f.tick()
			}
			awaitAttempt(f, f.e.active[taskKey{"G-1", "T-1"}])
			f.tick()
			before := f.task("T-1")
			addPrerequisite(t, f)
			f.tick()
			if task := f.task("T-1"); task.Status != graph.Paused || task.Attempt != 1 || task.PauseReason != before.PauseReason {
				t.Fatal("add changed paused task", task)
			}
			next := f.commit(map[string]string{"wait.txt": "landed after pause"})
			landPrerequisite(t, f, next)
			ready, _ := holdControlTask(f, "T-1")
			if reason == graph.AnswerWait {
				humanAnswer(t, f, "T-1")
			} else {
				selectExecution(t, f, "task", "start", "G-1/T-1")
			}
			f.tick()
			awaitSignal(t, f.waitCtx, ready)
			j := f.e.active[taskKey{"G-1", "T-1"}]
			f.tick()
			awaitAttempt(f, j)
			designOK(t, f.e.collect(f.ctx))
			assertPrerequisiteRestart(t, f, 2, graph.ReadyStatus)
		}))
	}
}

func prerequisiteFailureChoice(t *testing.T) {
	for _, timing := range []string{"advisor open", "answer saved", "restarted"} {
		t.Run(timing, parallelFixtureBubble(func(t *testing.T) {
			f, _, source := splitRetryFixture(t, "id corrected")
			_, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"G-1","add":[{"title":"wait","spec":"new prerequisite","touches":["wait.txt"]}]}`), "human")
			designOK(t, err)
			selectExecution(t, f, "task", "stop", "G-1/T-2")
			entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			if timing == "advisor open" {
				f.provider.set("T-1/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
					close(entered)
					<-ctx.Done()
					close(canceled)
					<-release
					return codex.Response{}, ctx.Err()
				})
			} else {
				f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
					return response(attemptAdviceReply(flowRequestID(req), "split")), nil
				})
				a := f.e.newAttempt(f.task("T-1"), nil)
				_, err = f.e.attemptAdvice(f.ctx, a, source)
				designOK(t, err)
			}
			if timing == "advisor open" {
				designOK(t, f.e.start(f.ctx, ref(f.task("T-1"))))
				awaitSignal(t, f.waitCtx, entered)
			}
			addPrerequisite(t, f)
			if timing == "restarted" {
				f.e = New(f.deps)
			}
			f.tick()
			if timing == "advisor open" {
				j := f.e.active[taskKey{"G-1", "T-1"}]
				awaitSignal(t, f.waitCtx, canceled)
				if f.task("T-1").Status != graph.Running {
					t.Fatal("did not join advisor")
				}
				close(release)
				awaitAttempt(f, j)
				f.tick()
			}
			assertPrerequisiteRestart(t, f, 4, graph.Pending)
			if countAttemptAdvice(t, f, source, true) != 0 {
				t.Fatal("stale choice applied")
			}
			notices, err := f.db.FailureChoiceNotices(f.ctx)
			designOK(t, err)
			if len(notices) != 2 {
				t.Fatal("prerequisite cancellation notified another failure", notices)
			}
			settings := f.e.settings()
			settings.Roles.Implementer.Model = "configured-implementer"
			useSettings(f, settings)
			fresh := make(chan codex.Request, 1)
			f.provider.set("T-1/configured-implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
				fresh <- req
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			})
			next := f.commit(map[string]string{"wait.txt": "landed"})
			landPrerequisite(t, f, next)
			f.tick()
			req := awaitSignal(t, f.waitCtx, fresh)
			if req.Model != "configured-implementer" {
				t.Fatal("prerequisite restart inherited the split model turn", req.Model)
			}
			prepares := runsAt(f.runs("T-1"), "prepare")
			last := prepares[len(prepares)-1]
			if last.Attempt != 4 || resumeBase(last) != next || last.Round != 1 {
				t.Fatal("stale choice did not restart prepare", last)
			}
		}))
	}
}

func prerequisiteChoiceRefusal(t *testing.T) {
	for _, mode := range []string{"edge changed", "no prerequisites", "write error"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) {
			f := prerequisiteFixture(t)
			designOK(t, f.e.Reset(f.ctx))
			f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
			f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
			if mode == "write error" {
				landPrerequisite(t, f, f.base)
				addPrerequisite(t, f)
			}
			source := openCaptureFailure(t, f)
			_, err := f.db.RecordAttemptAdvice(f.ctx, ref(f.task("T-1")), source, f.clock.Now())
			designOK(t, err)
			reached, release := make(chan struct{}), make(chan struct{})
			f.e.beforeAttempt = func() { close(reached); <-release }
			designOK(t, f.e.start(f.ctx, ref(f.task("T-1"))))
			awaitSignal(t, f.waitCtx, reached)
			j := f.e.active[taskKey{"G-1", "T-1"}]
			if mode == "no prerequisites" {
				_, err = f.db.UpdateGoal(f.ctx, []byte(`{"id":"G-1","update":[{"id":"T-1","spec":"changed source definition"}]}`), "human")
				designOK(t, err)
			} else if mode == "edge changed" {
				addPrerequisite(t, f)
			}
			if mode == "write error" {
				scopeSQL(t, f, `CREATE TRIGGER reject_choice_write BEFORE INSERT ON events WHEN NEW.kind='note' AND json_extract(NEW.payload,'$.model_turn') IS NOT NULL BEGIN SELECT RAISE(FAIL,'choice write failed'); END`)
			}
			// Resume sees the frozen source before stopTasks can cancel the context.
			close(release)
			awaitAttempt(f, j)
			out := <-j.done
			j.done <- out
			if mode == "edge changed" {
				if out.err != nil || !out.restartStop {
					t.Fatal("stale writer refusal not a prerequisite stop", out)
				}
				f.tick()
				assertPrerequisiteRestart(t, f, 2, graph.Pending)
			} else {
				if out.err == nil {
					t.Fatal("real choice error hidden", out)
				}
				if mode == "no prerequisites" && !errors.Is(out.err, store.ErrFailureSourceChanged) {
					t.Fatal("lost typed source error", out.err)
				}
				if mode == "write error" && !strings.Contains(out.err.Error(), "choice write failed") {
					t.Fatal("injected store write did not run", out.err)
				}
				if err = f.e.Tick(f.ctx); err == nil {
					t.Fatal("collection hid choice error")
				}
			}
		}))
	}
}

// Pause the actual failed stage after FinishRun committed, before failureChoice
// can observe cancellation. The next Tick must derive the stop reason durably.
func prerequisiteFailureReturnRace(t *testing.T) {
	f := prerequisiteFixture(t)
	entered, release := make(chan store.Run, 1), make(chan struct{})
	var once sync.Once
	original := f.e.deps.AfterWake
	f.e.deps.AfterWake = func() {
		original()
		run, err := f.db.LastRun(f.ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"}, "capture")
		if err == nil && run.Status == "failed" && run.Failure == graph.EmptyCandidate {
			once.Do(func() { entered <- run; <-release })
		}
	}
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(laneTerminal("submit")), nil
	})
	f.tick()
	source := awaitSignal(t, f.waitCtx, entered)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	addPrerequisite(t, f)
	// Cancellation itself carries no in-memory stop reason, as after process loss.
	j.cancel()
	close(release)
	awaitAttempt(f, j)
	out := <-j.done
	j.done <- out
	if out.err != nil || out.event.Failure != graph.Interrupted || j.restartStop {
		t.Fatal("failureChoice did not return its canceled exhausted source", out)
	}
	f.tick()
	assertPrerequisiteRestart(t, f, 2, graph.Pending)
	if source.Status != "failed" || countAttemptAdvice(t, f, source.ID, false) != 0 {
		t.Fatal("cancellation rewrote or judged exhausted source", source)
	}
	assertPrerequisiteNoChoice(t, f)
}

func prerequisiteMovedChoice(t *testing.T) {
	f, _, source := splitRetryFixture(t, "id corrected")
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	original := f.e.deps.AfterWake
	f.e.deps.AfterWake = func() {
		original()
		children, err := f.db.LaneRuns(f.ctx, source)
		if err == nil && len(children) == 1 && children[0].Status == "succeeded" {
			once.Do(func() { close(entered); <-release })
		}
	}
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	designOK(t, f.e.start(f.ctx, ref(f.task("T-1"))))
	j := f.e.active[taskKey{"G-1", "T-1"}]
	awaitSignal(t, f.waitCtx, entered)
	_, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"G-1","add":[{"title":"wait","spec":"new prerequisite","touches":["wait.txt"]}],"update":[{"id":"T-1","add_deps":["1"]}]}`), "human")
	designOK(t, err)
	designOK(t, f.db.RestartAttempt(f.ctx, ref(f.task("T-1")), 3, f.clock.Now()))
	close(release)
	awaitAttempt(f, j)
	out := <-j.done
	j.done <- out
	if out.err != nil || !out.restartStop {
		t.Fatal("moved split writer was not a stop", out)
	}
	designOK(t, f.e.collect(f.ctx))
	assertPrerequisiteRestart(t, f, 4, graph.ReadyStatus)
	if countAttemptAdvice(t, f, source, true) != 0 {
		t.Fatal("retired split applied")
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 2 {
		t.Fatal("no-op collection emitted a failure notice", notices)
	}
}
