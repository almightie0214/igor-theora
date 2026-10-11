package engine

import (
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkStoppedCurate(t *testing.T, f *fixture, id int64) {
	runs := curateRuns(t, f)
	if len(runs) != 1 || runs[0].ID != id || runs[0].Status != "interrupted" || runs[0].Failure != graph.Interrupted || runs[0].FinishedAt.IsZero() {
		t.Fatalf("stopped curate: %+v", runs)
	}
}

func TestCuratorResetClosesDoneTaskRun(t *testing.T) {
	t.Parallel()
	f := newCurator(t)
	f.transition("t1", graph.Event{Kind: graph.Retry, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	f.transition("t1", graph.Event{Kind: graph.AttemptMerged, Commit: f.base})
	before := f.task("t1")
	if before.Status != graph.Done {
		t.Fatal("fixture Task is not done")
	}
	seedCurator(f, 20)
	old, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "curate", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	// A new Engine has no in-memory worker; do not bypass startup reset.
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	checkStoppedCurate(t, f, old)
	checkCurator(t, f)
	waitCurator(t, f)
	runs := curateRuns(t, f)
	if len(runs) != 2 || runs[1].Status != "succeeded" || runs[1].ID == old || runs[1].Attempt != 0 {
		t.Fatalf("next curate: %+v", runs)
	}
	if lessonFile(t, f, "digest.md") != digestText("20", "New digest") {
		t.Fatal("next digest not written")
	}
	if !reflect.DeepEqual(f.task("t1"), before) {
		t.Fatal("reset or curate changed done Task")
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if len(curateRuns(t, f)) != 2 {
		t.Fatal("reset was not idempotent")
	}
}
