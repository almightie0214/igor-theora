package engine

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestStoppedGoalDoesNotStart(t *testing.T) {
	t.Parallel()
	t.Run("touches", testStoppedTouches)
	t.Run("Goal review", testStoppedReview)
	t.Run("active", func(t *testing.T) { testStoppedAttempt(t, false) })
	t.Run("replacement until", func(t *testing.T) { testStoppedAttempt(t, true) })
}

func stopFixtureGoal(t *testing.T, f *fixture, stopped bool) {
	if _, err := f.db.SetGoalStopped(f.ctx, "g1", stopped); err != nil {
		t.Fatal(err)
	}
}

func testStoppedTouches(t *testing.T) {
	t.Parallel()
	f := newFixture(t, controlTasks("t1"), nil)
	addTouchGoal(t, f, []string{"x"}, []string{"t1.txt", "x.txt"})
	a, releaseA := holdControlTask(f, "t1")
	b, releaseB := holdControlTask(f, "x")
	stopFixtureGoal(t, f, true)
	f.tick()
	awaitSignal(t, b)
	if len(f.runs("t1")) != 0 || f.task("t1").Status != graph.ReadyStatus {
		t.Fatal("stopped Goal started", f.task("t1"))
	}
	stopFixtureGoal(t, f, false)
	f.tick()
	if len(f.runs("t1")) != 0 {
		t.Fatal("touches not held by B")
	}
	close(releaseB)
	f.until(func() bool { return f.e.active[taskKey{"g1", "t1"}] != nil })
	awaitSignal(t, a)
	task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "x", ID: "x"})
	if err != nil || task.Status != graph.Done {
		t.Fatal("B not merged before A", task, err)
	}
	finishControlTask(t, f, "t1", releaseA)
}

func testStoppedReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, twoReviewTasks(), nil)
	for _, id := range []string{"t1", "t2"} {
		f.transition(id, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition(id, graph.Event{Kind: graph.AttemptStarted})
		seedTaskMerge(f, id)
		f.transition(id, graph.Event{Kind: graph.AttemptMerged, Commit: f.base})
	}
	stopFixtureGoal(t, f, true)
	f.tick()
	if f.task("goal-review").Status != graph.ReadyStatus || len(f.runs("goal-review")) != 0 {
		t.Fatal("stopped Goal review started")
	}
	stopFixtureGoal(t, f, false)
	f.until(func() bool { return f.task("goal-review").Status == graph.Done })
	if len(runsAt(f.runs("goal-review"), "goal_review")) != 1 {
		t.Fatal("Goal review did not start")
	}
}

func testStoppedAttempt(t *testing.T, replace bool) {
	t.Parallel()
	f := newFixture(t, controlTasks("t1"), nil)
	a, releaseA := holdControlTask(f, "t1")
	b, releaseB := holdControlTask(f, "x")
	tasks := []graph.Task{{GoalID: "x", ID: "x", Title: "X", Spec: "s", Status: graph.Pending, Touches: []string{"x.txt"}}}
	edges := []graph.Edge{{GoalID: "x", FromGoal: "g1", From: "t1", To: "x"}}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "x", Title: "X", Spec: "s", Issue: 10}, tasks, edges); err != nil {
		t.Fatal(err)
	}
	setControl(t, f, store.ControlUntil, "x/x")
	f.tick()
	awaitSignal(t, a)
	first := runsAt(f.runs("t1"), "implement")[0]
	stopFixtureGoal(t, f, true)
	f.tick()
	wantControl(t, f, store.ControlUntil, "x/x")
	if f.e.active[taskKey{"x", "x"}] != nil {
		t.Fatal("B bypassed its prerequisite")
	}
	if replace {
		replaceControlEngine(t, f)
		f.tick()
		awaitSignal(t, a)
		wantControl(t, f, store.ControlUntil, "x/x")
	}
	finishControlTask(t, f, "t1", releaseA)
	if replace {
		checkControlContinuation(t, f, "t1", first)
	} else {
		runs := runsAt(f.runs("t1"), "implement")
		if len(runs) != 1 || runs[0].ID != first.ID || runs[0].Status != "succeeded" {
			t.Fatal("active attempt replaced", runs)
		}
	}
	awaitSignal(t, b)
	close(releaseB)
	f.until(func() bool {
		task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "x", ID: "x"})
		return err == nil && task.Status == graph.Done
	})
	if f.task("t1").Attempt != first.Attempt || len(runsAt(f.runs("t1"), "merge")) != 1 {
		t.Fatal("attempt did not merge once")
	}
	wantControl(t, f, store.ControlStopped, "")
}

func TestControlPlanStoppedGoals(t *testing.T) {
	t.Parallel()
	tasks := []graph.Task{
		{GoalID: "a", ID: "ready", Seq: 1, Status: graph.ReadyStatus},
		{GoalID: "a", ID: "running", Seq: 2, Status: graph.Running},
		{GoalID: "b", ID: "ready", Seq: 3, Status: graph.ReadyStatus},
	}
	stopped := map[string]bool{"a": true}
	for _, mode := range []string{store.ControlRunning, store.ControlUntil} {
		p, next := controlPlan(store.RunControl{Mode: mode, Target: "b"}, tasks, nil, controlBusy{}, stopped)
		if next != "" || p.mode != mode {
			t.Fatal(p, next)
		}
		if p.allows(ref(tasks[0]), false) || !p.allows(ref(tasks[1]), true) || !p.allows(ref(tasks[2]), false) {
			t.Fatal("admission", p)
		}
	}
	checkStoppedDrain(t, tasks, stopped)
	p, next := controlPlan(store.RunControl{Mode: store.ControlUntil, Target: "a/running"}, tasks, nil, controlBusy{}, stopped)
	if next != "" || p.mode != store.ControlUntil || !p.allows(ref(tasks[1]), true) || p.allows(ref(tasks[2]), true) {
		t.Fatal(p, next)
	}
}

func checkStoppedDrain(t *testing.T, tasks []graph.Task, stopped map[string]bool) {
	for _, busy := range []controlBusy{{}, {active: 1}, {continued: 1}, {reads: true}} {
		p, next := controlPlan(store.RunControl{Mode: store.ControlUntil, Target: "a/ready"}, tasks[:1], nil, busy, stopped)
		want, reason := store.ControlDraining, "until reached"
		if busy == (controlBusy{}) {
			want, reason = store.ControlStopped, "drained"
		}
		if p.mode != want || next != want || p.reason != reason {
			t.Fatal(p, next, want, reason)
		}
	}
}
