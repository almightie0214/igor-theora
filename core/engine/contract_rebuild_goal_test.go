package engine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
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
	if err := f.db.FinishRun(f.ctx, idRun, "succeeded", "", `{"expected_old":"`+f.base+`","new":"`+head+`"}`, f.clock.Now()); err != nil {
		f.t.Fatal(err)
	}
}

func recordBuildGoal(f *fixture, head string) {
	f.e.mu.Lock()
	defer f.e.mu.Unlock()
	goal, tasks, err := f.db.RegisterGoal(f.ctx, graph.Goal{Title: "build-" + head[:12], Spec: "Admission"}, []graph.Task{{Title: "change", Spec: "Implement change", Status: graph.Pending, Touches: []string{"core/"}}}, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	finishBuildTask(f, goal.ID, tasks[0].ID, head)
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

func caseRebuildHistoryBatch(t *testing.T) {
	for _, count := range []int{1, 1200} {
		t.Run(fmt.Sprint(count), parallelFixtureBubble(func(t *testing.T) {

			f, s := newGoalBuild(t, oneTask())
			seedBuildHistory(f, count)
			f.e = New(f.deps)
			f.e.startAfter = f.clock.Now().Add(time.Hour)
			head := f.commit(map[string]string{"docs/new.md": "documentation\n"})
			f.moveMain(head)
			recordBuildGoal(f, head)
			for _, entry := range []string{"first Tick", "repeat Tick", "first CanSwitch", "repeat CanSwitch"} {
				before := []int{len(f.calls("IsAncestor")), len(f.calls("CommitsBetween")), len(f.calls("BuildChanged"))}
				if entry == "first Tick" || entry == "repeat Tick" {
					f.tick()
				} else {
					assertNoGoalBuild(f)
				}
				if f.e.building != nil || len(s.heads) != 0 || f.e.buildHead != head || f.e.buildTried != f.base {
					t.Fatal("documentation consumed a switch point", f.log.String())
				}
				want := 0
				if entry == "first Tick" {
					want = 1
				}
				for i, method := range []string{"IsAncestor", "CommitsBetween", "BuildChanged"} {
					calls := len(f.calls(method)) - before[i]
					if calls != want {
						t.Fatalf("%s %s: %d calls with %d historical tasks; want %d", entry, method, calls, count, want)
					}
				}
				t.Logf("history=%d %s: IsAncestor=%d CommitsBetween=%d BuildChanged=%d; no build", count, entry, want, want, want)
			}
			assertHistoryAdmission(f)
			head = f.commit(map[string]string{"core/new.go": "new binary\n"})
			f.moveMain(head)
			finishBuildTask(f, "G-1", "T-1", head)
			f.e.LockSwitch()
			safe, err := f.e.CanSwitch(f.ctx)
			f.e.UnlockSwitch()
			if err != nil || safe || f.e.building == nil {
				t.Fatal("unbuilt code completion did not block switching and start a build", safe, err)
			}
			assertGoalBuild(f, s, head)
		}))
	}
}

func assertHistoryAdmission(f *fixture) {
	selectExecution(f.t, f, "goal", "stop", "G-1")
	adm, admTasks, err := f.db.RegisterGoal(f.ctx, graph.Goal{Title: "admission", Spec: "Admission"}, []graph.Task{{Title: "waiting", Spec: "Implement waiting", Status: graph.Pending, Touches: []string{"waiting.txt"}}}, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	admGoal, admTask := adm.ID, admTasks[0].ID
	f.tick()
	selectExecution(f.t, f, "goal", "stop", admGoal)
	selectExecution(f.t, f, "goal", "start", admGoal)
	task := reviewTask(f, admGoal, admTask)
	runs, err := f.db.Runs(f.ctx, ref(task), nil)
	if err != nil || len(runs) != 0 || task.Attempt != 0 || task.Status != graph.ReadyStatus {
		f.t.Fatal("selection must precede execution", task, runs, err)
	}
	entered := make(chan struct{})
	f.provider.set(admTask+"/implementer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	before := len(f.calls("CommitsBetween"))
	f.e.startAfter = time.Time{}
	f.tick()
	if len(f.calls("CommitsBetween")) != before || reviewTask(f, admGoal, admTask).Attempt != 1 {
		f.t.Fatal("unchanged head repeated the batch lookup or did not start an attempt", f.log.String())
	}
	awaitSignal(f.t, f.ctx, entered)
	task = reviewTask(f, admGoal, admTask)
	runs, err = f.db.Runs(f.ctx, ref(task), nil)
	if err != nil || len(runsAt(runs, "prepare")) != 1 || len(runsAt(runs, "implement")) != 1 {
		f.t.Fatal("selected task did not reach actual prepare and implement runs", runs, err)
	}
}

func seedBuildHistory(f *fixture, count int) {
	normal := count
	if count > 1 {
		normal--
	}
	tasks := make([]graph.Task, normal)
	for i := range tasks {
		title := fmt.Sprintf("old-%d", i)
		tasks[i] = graph.Task{ID: fmt.Sprintf("%d", i+1), Title: title, Spec: "Implement " + title, Status: graph.Pending, Touches: []string{"core/history.go"}}
	}
	hist, assigned, err := f.db.RegisterGoal(f.ctx, graph.Goal{Title: "history", Spec: "Admission"}, tasks, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, task := range assigned {
		if task.GoalReview {
			continue
		}
		f.base = f.commit(map[string]string{"core/history.go": task.ID + "\n"})
		finishBuildTask(f, hist.ID, task.ID, f.base)
	}
	for _, task := range assigned {
		if task.GoalReview {
			finishBuildTask(f, hist.ID, task.ID, f.base)
		}
	}
	part, err := f.db.Tasks(f.ctx, hist.ID)
	if err != nil || len(part) != count || graph.GoalStatus(part) != "done" {
		f.t.Fatal("historical Goal must be complete and eligible", err)
	}
}

func caseRebuildIntermediateDiff(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseRebuildIntermediateDiff)
}

func bubblecaseRebuildIntermediateDiff(t *testing.T) {

	f, s := newGoalBuild(t, oneTask())
	f.base = f.commit(map[string]string{"core/change.go": "original\n"})
	f.e = New(f.deps)
	f.e.startAfter = f.clock.Now().Add(time.Hour)
	completion := f.commit(map[string]string{"core/change.go": "completed code\n"})
	recordBuildGoal(f, completion)
	head := f.commit(map[string]string{"core/change.go": "original\n", "docs/end.md": "documentation\n"})
	f.moveMain(head)
	if changed, err := f.git.BuildChanged(f.ctx, f.base, head); err != nil || changed {
		t.Fatal("fixture final tree must have no build diff", changed, err)
	}
	f.tick()
	assertGoalBuild(f, s, head)
}

func caseRebuildGoalBoundary(t *testing.T) {
	for _, boundary := range []string{"last merge", "review pass", "restart"} {
		t.Run(boundary, parallelFixtureBubble(func(t *testing.T) {

			tasks := twoReviewTasks()
			if boundary == "restart" {
				tasks = oneTask()
			}
			f, s := newGoalBuild(t, tasks)
			head := f.commit(map[string]string{"core/change.go": "new binary\n"})
			f.moveMain(head)
			finishBuildTask(f, "G-1", "T-1", head)
			if boundary == "restart" {
				f.e = New(f.deps)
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
			finishBuildTask(f, "G-1", "T-2", head)
			f.e.startAfter = time.Time{}
			f.until(func() bool { return f.task("T-3").Status == graph.Done })
			if f.remoteHead() != head || f.task("T-3").MergedCommit != head {
				t.Fatal("Goal review changed the integration head", f.task("T-3"))
			}
			if f.e.building == nil {
				f.tick()
			}
			assertGoalBuild(f, s, head)
		}))
	}
}

func caseRebuildCompletionOrder(t *testing.T) {
	for _, order := range []string{"docs before code", "code before docs", "code before review", "comparison candidate", "comparison on main"} {
		t.Run(order, parallelFixtureBubble(func(t *testing.T) {

			f, s := newGoalBuild(t, twoReviewTasks())
			var docsGoal, docsReview string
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
				dg, dtasks, err := f.db.RegisterGoal(f.ctx, graph.Goal{Title: "docs", Spec: "Admission"}, []graph.Task{
					{ID: "1", Title: "a", Spec: "Implement a", Status: graph.Pending, Touches: []string{"docs/a.md"}},
					{ID: "2", Title: "b", Spec: "Implement b", Status: graph.Pending, Touches: []string{"docs/b.md"}},
				}, nil)
				if err != nil {
					t.Fatal(err)
				}
				docsGoal, docsReview = dg.ID, dtasks[2].ID
				finishBuildTask(f, docsGoal, dtasks[0].ID, docs)
				finishBuildTask(f, docsGoal, dtasks[1].ID, docs)
			}
			candidate := ""
			if order == "comparison candidate" {
				candidate = f.commit(map[string]string{"core/arm.go": "unmerged candidate\n"})
				f.resetHead(f.base)
			}
			head := f.commit(map[string]string{"core/change.go": "intermediate source\n"})
			f.moveMain(head)
			finishBuildTask(f, "G-1", "T-1", head)
			if order == "comparison candidate" || order == "comparison on main" {
				if candidate == "" {
					candidate = head
				}
				cg, ctasks, err := f.db.RegisterGoal(f.ctx, graph.Goal{Title: "compared", Spec: "Admission", Compare: true}, []graph.Task{{Title: "arm", Spec: "Implement arm", Status: graph.Pending, Touches: []string{"core/"}, Compare: `{}`}}, nil)
				if err != nil {
					t.Fatal(err)
				}
				finishBuildTask(f, cg.ID, ctasks[0].ID, candidate)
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
				finishBuildTask(f, "G-1", "T-2", head)
				f.e.startAfter = time.Time{}
				f.until(func() bool { return f.task("T-3").Status == graph.Done })
			} else {
				completeDocsAfterCode(f, order, docsGoal, docsReview)
				head = f.remoteHead()
			}
			if f.e.building == nil {
				f.tick()
			}
			assertGoalBuild(f, s, head)
		}))
	}
}

func completeDocsAfterCode(f *fixture, order, docsGoal, docsReview string) {
	if order == "code before docs" {
		head := f.commit(map[string]string{"docs/done.md": "documentation\n"})
		f.moveMain(head)
		recordBuildGoal(f, head)
		return
	}
	selectExecution(f.t, f, "goal", "stop", "G-1")
	f.e.startAfter = time.Time{}
	f.until(func() bool { return reviewTask(f, docsGoal, docsReview).Status == graph.Done })
	if reviewTask(f, docsGoal, docsReview).MergedCommit != f.remoteHead() {
		f.t.Fatal("review pass did not record completion head")
	}
}
