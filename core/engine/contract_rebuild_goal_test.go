package engine

import (
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func finishBuildTask(f *fixture, goal, id, head string) {
	for _, event := range []graph.Event{{Kind: graph.DependenciesDone, AllDependenciesDone: true}, {Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: head}} {
		task := reviewTask(f, goal, id)
		if event.Kind == graph.DependenciesDone && task.Status == graph.ReadyStatus {
			continue
		}
		tr, err := graph.Next(task, event)
		if err != nil {
			f.t.Fatal(err)
		}
		if err := f.db.ApplyTransition(f.ctx, ref(task), tr, f.clock.Now()); err != nil {
			f.t.Fatal(err)
		}
	}
	idRun, err := f.db.StartRun(f.ctx, store.Run{GoalID: goal, TaskID: id, Attempt: 1, Round: 1, Stage: "merge", StartedAt: f.clock.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, idRun, "succeeded", "", `{"expected_old":"`+f.base+`","new":"`+head+`"}`, store.Usage{}, f.clock.Now()); err != nil {
		f.t.Fatal(err)
	}
}

func recordBuildGoal(f *fixture, head string) {
	f.e.mu.Lock()
	defer f.e.mu.Unlock()
	id := "build-" + head[:12]
	addExecutionGoal(f.t, f, id, []graph.Task{{ID: "change", Touches: []string{"core/"}}}, nil)
	finishBuildTask(f, id, "change", head)
}

func newGoalBuild(t *testing.T, tasks []graph.Task) (*fixture, *testSwitch) {
	f := newFixture(t, tasks, nil)
	enableBuild(f)
	s := &testSwitch{enabled: true}
	f.deps.Switch, f.e.deps.Switch = s, s
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	return f, s
}

func assertNoGoalBuild(f *fixture) {
	if f.e.building != nil {
		f.t.Fatal("non-switching merge started a build", f.log.String())
	}
	f.e.LockSwitch()
	safe, err := f.e.CanSwitch(f.ctx)
	f.e.UnlockSwitch()
	if err != nil || !safe || f.e.building != nil {
		f.t.Fatal("non-switching merge blocked replacement", safe, err, f.log.String())
	}
}

func assertGoalBuild(f *fixture, s *testSwitch, head string) {
	awaitBuild(f, f.e.building)
	f.tick()
	if len(s.heads) != 1 || s.heads[0] != head {
		f.t.Fatal("completion did not build judgment head", s.heads, head, f.log.String())
	}
}

func caseRebuildGoalBoundary(t *testing.T) {
	for _, boundary := range []string{"last merge", "review pass", "switch marked", "restart"} {
		t.Run(boundary, func(t *testing.T) {
			t.Parallel()
			tasks := twoReviewTasks()
			if boundary == "restart" {
				tasks = oneTask()
			}
			tasks[0].SwitchOnMerge = boundary == "switch marked"
			f, s := newGoalBuild(t, tasks)
			head := f.commit(map[string]string{"core/change.go": "new binary\n"})
			f.moveMain(head)
			finishBuildTask(f, "g1", "t1", head)
			if boundary == "restart" {
				f.e = New(f.deps)
			}
			if boundary == "switch marked" || boundary == "restart" {
				f.tick()
				assertGoalBuild(f, s, head)
				return
			}
			f.tick()
			assertNoGoalBuild(f)
			if boundary == "last merge" {
				head = f.commit(map[string]string{"docs/done.md": "complete\n"})
				f.moveMain(head)
			}
			finishBuildTask(f, "g1", "t2", head)
			f.e.startAfter = time.Time{}
			f.until(func() bool { return f.task("goal-review").Status == graph.Done })
			if f.remoteHead() != head || f.task("goal-review").MergedCommit != head {
				t.Fatal("Goal review changed the integration head", f.task("goal-review"))
			}
			if f.e.building == nil {
				f.tick()
			}
			assertGoalBuild(f, s, head)
		})
	}
}

func caseRebuildCompletionOrder(t *testing.T) {
	for _, order := range []string{"docs before code", "code before docs", "code before review", "comparison candidate", "comparison on main"} {
		t.Run(order, func(t *testing.T) {
			t.Parallel()
			f, s := newGoalBuild(t, twoReviewTasks())
			if order == "docs before code" {
				docs := f.commit(map[string]string{"docs/done.md": "documentation\n"})
				f.moveMain(docs)
				recordBuildGoal(f, docs)
				f.tick()
				assertNoGoalBuild(f)
			}
			if order == "code before review" {
				docs := f.commit(map[string]string{"docs/done.md": "documentation\n"})
				f.moveMain(docs)
				addExecutionGoal(t, f, "docs", []graph.Task{{ID: "a", Touches: []string{"docs/a.md"}}, {ID: "b", Touches: []string{"docs/b.md"}}}, nil)
				finishBuildTask(f, "docs", "a", docs)
				finishBuildTask(f, "docs", "b", docs)
			}
			candidate := ""
			if order == "comparison candidate" {
				candidate = f.commit(map[string]string{"core/arm.go": "unmerged candidate\n"})
				f.resetHead(f.base)
			}
			head := f.commit(map[string]string{"core/change.go": "intermediate source\n"})
			f.moveMain(head)
			finishBuildTask(f, "g1", "t1", head)
			if order == "comparison candidate" || order == "comparison on main" {
				if candidate == "" {
					candidate = head
				}
				addExecutionGoal(t, f, "compared", []graph.Task{{ID: "arm", Touches: []string{"core/"}, Compare: `{}`}}, nil)
				finishBuildTask(f, "compared", "arm", candidate)
			}
			f.tick()
			assertNoGoalBuild(f)
			if order != "code before docs" && order != "code before review" {
				if err := f.e.Leave(f.ctx); err != nil {
					t.Fatal(err)
				}
				f.e = New(f.deps)
				f.e.startAfter = f.clock.Now().Add(time.Hour)
				f.tick()
				assertNoGoalBuild(f)
				finishBuildTask(f, "g1", "t2", head)
				f.e.startAfter = time.Time{}
				f.until(func() bool { return f.task("goal-review").Status == graph.Done })
			} else {
				completeDocsAfterCode(f, order)
				head = f.remoteHead()
			}
			if f.e.building == nil {
				f.tick()
			}
			assertGoalBuild(f, s, head)
		})
	}
}

func completeDocsAfterCode(f *fixture, order string) {
	if order == "code before docs" {
		head := f.commit(map[string]string{"docs/done.md": "documentation\n"})
		f.moveMain(head)
		recordBuildGoal(f, head)
		return
	}
	selectExecution(f.t, f, "goal", "stop", "g1")
	f.e.startAfter = time.Time{}
	f.until(func() bool { return reviewTask(f, "docs", "goal-review").Status == graph.Done })
	if reviewTask(f, "docs", "goal-review").MergedCommit != f.remoteHead() {
		f.t.Fatal("review pass did not record completion head")
	}
}
