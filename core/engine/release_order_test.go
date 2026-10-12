package engine

import (
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestE2ELandSelectsFinalMergedCommit(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	earlier := f.task("t1").MergedCommit
	f.gitCmd("checkout", "-b", "unlanded", earlier)
	f.write("later.txt", "not on main yet\n")
	f.gitCmd("add", "later.txt")
	f.gitCmd("commit", "-qm", "later merge")
	later := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("checkout", "main")
	f.gitCmd("merge", "--ff-only", earlier)
	f.gitCmd("branch", "-D", "goal/g1")
	tasks := []graph.Task{
		{GoalID: "g2", ID: "a-late", Title: "late", Spec: "late", Status: graph.ReadyStatus},
		{GoalID: "g2", ID: "z-early", Title: "early", Spec: "early", Status: graph.ReadyStatus},
	}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: "g2", Title: "g2", Spec: "g2"}, tasks, nil); err != nil {
		t.Fatal(err)
	}
	// The later merge's run starts first; registration and run start order both
	// disagree with the commit chain. All lifecycle writes have the same time.
	lateRun := startPastMerge(t, f, tasks[0])
	earlyRun := startPastMerge(t, f, tasks[1])
	finishPastMerge(t, f, tasks[1], earlyRun, earlier)
	finishPastMerge(t, f, tasks[0], lateRun, later)
	completePastReview(t, f, "g2", later)
	latest, _, err := f.db.LatestGoalMergedTask(f.ctx, "g2", f.git.IsAncestor)
	if err != nil || latest.ID != "a-late" || latest.MergedCommit != later {
		t.Fatalf("latest %+v %v", latest, err)
	}
	f.gitCmd("branch", "goal/g2", later)
	f.e.deps.Hosting = &testHosting{f: f}
	if err := f.db.SetGoalPR(f.ctx, "g2", 7); err != nil {
		t.Fatal(err)
	}
	target, ready, err := f.e.releaser().Next(f.ctx, false)
	if err != nil || !ready || target.Task.ID != "a-late" {
		t.Fatalf("land target %+v %v %v", target, ready, err)
	}
	f.gitCmd("branch", "-D", "goal/g2")
	f.e = New(f.deps)
	f.tick()
	goal, err := f.db.Goal(f.ctx, "g2")
	if err != nil || goal.LandedCommit != "" {
		t.Fatalf("unlanded final commit marked landed: %+v %v", goal, err)
	}
	f.gitCmd("merge", "--ff-only", "unlanded")
	f.e = New(f.deps)
	f.tick()
	goal, err = f.db.Goal(f.ctx, "g2")
	if err != nil || goal.LandedCommit != later {
		t.Fatalf("final commit not marked landed: %+v %v", goal, err)
	}
}

// Keep the final review complete while exercising the retained landing path.
func completePastReview(t *testing.T, f *fixture, goal, commit string) {
	review, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: goal, ID: "goal-review"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.transition(f.ctx, review, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.CompleteReviewedTask(f.ctx, goal, "goal-review", commit, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func startPastMerge(t *testing.T, f *fixture, task graph.Task) int64 {
	if err := f.e.transition(f.ctx, task, graph.Event{Kind: graph.AttemptStarted}); err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: task.GoalID, TaskID: task.ID, Attempt: 1, Round: 1, Stage: "merge", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func finishPastMerge(t *testing.T, f *fixture, task graph.Task, id int64, commit string) {
	task, err := f.db.Task(f.ctx, ref(task))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.transition(f.ctx, task, graph.Event{Kind: graph.AttemptMerged, Commit: commit}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", "{}", store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}
