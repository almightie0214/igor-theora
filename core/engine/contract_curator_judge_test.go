package engine

import (
	"fmt"
	"reflect"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

func caseCuratorRunReads(t *testing.T) {
	var baseline map[string]int64
	for _, count := range []int{1, 10} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture(t, []graph.Task{{ID: "T-1"}, {ID: "T-2"}}, []graph.Edge{{From: "T-1", To: "T-2"}}, "runs", "events", "tasks")
				seedCuratorHistory(t, f, count)
				snapshot := installReadCounters(t, f, "runs", "events", "tasks")
				last, recent, err := f.e.curatorHistory(f.ctx)
				want := map[string]curatorRecord{"implementer": {Material: "implementer", Through: count, failed: true}}
				if err != nil || last != "implementer" || !reflect.DeepEqual(recent, want) {
					t.Fatalf("history = %q %+v %v, want %+v", last, recent, err, want)
				}
				reads := snapshot()
				if count == 1 {
					baseline = reads
				}
				if !reflect.DeepEqual(reads, baseline) || reads["runs"] != 1 || reads["events"] != 1 || reads["tasks"] != 0 {
					t.Fatalf("reads = %v, baseline = %v", reads, baseline)
				}
			})
		})
	}
}

func seedCuratorHistory(t *testing.T, f *fixture, count int) {
	t.Helper()
	for i := 1; i <= count; i++ {
		goal, taskID := "G-1", "T-1"
		if i > 1 {
			tasks := []graph.Task{{ID: "1", Status: graph.ReadyStatus}, {ID: "2", Status: graph.Pending}}
			created, assigned, err := f.db.RegisterGoal(f.ctx, graph.Goal{}, tasks, []graph.Edge{{From: "1", To: "2"}})
			if err != nil {
				t.Fatal(err)
			}
			goal, taskID = created.ID, assigned[0].ID
		}
		id, err := f.db.StartRun(f.ctx, store.Run{GoalID: goal, TaskID: taskID, Stage: "curate", StartedAt: f.clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		for _, note := range []string{`{"operator_action":{"action":"start"}}`, fmt.Sprintf(`{"material":"implementer","through":%d}`, i), `{"material":"reviewer","through":999}`} {
			if err := f.db.AppendEvent(f.ctx, id, "note", note, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.db.FinishRun(f.ctx, id, "failed", graph.InternalError, `{"digest":"unused"}`, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

func caseCuratorResetRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		var ended []store.Run
		for _, status := range []string{"succeeded", "failed", "running"} {
			id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Stage: "curate", StartedAt: f.clock.Now(), Worktree: "curator-tree"})
			if err != nil {
				t.Fatal(err)
			}
			if status != "running" {
				var failure graph.Failure
				if status == "failed" {
					failure = graph.InternalError
				}
				if err := f.db.FinishRun(f.ctx, id, status, failure, `{"digest":"preserved"}`, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, StartedAt: f.clock.Now()}); err != nil {
			t.Fatal(err)
		}
		ended = append(ended, f.runs("T-1")[:2]...)
		if err := f.e.resetCurator(f.ctx); err != nil {
			t.Fatal(err)
		}
		runs := f.runs("T-1")
		if len(runs) != 4 || !reflect.DeepEqual(runs[:2], ended) || runs[2].Status != "interrupted" || runs[2].Failure != graph.Interrupted || runs[2].FinishedAt.IsZero() || runs[3].Status != "running" {
			t.Fatalf("reset changed wrong runs: %+v; ended before: %+v", runs, ended)
		}
	})
}

func caseCuratorPublicationFailureKeepsDigest(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseCuratorPublicationFailureKeepsDigest)
}

func bubblecaseCuratorPublicationFailureKeepsDigest(t *testing.T) {

	f := newCurator(t)
	seedCurator(f, 20)
	before := digestText("0", "Current")
	f.write(".theora/lessons/digest.md", before)
	if err := os.Mkdir(filepath.Join(f.e.lessonsDir(), "digest-0.md"), 0700); err != nil {
		t.Fatal(err)
	}
	checkCurator(t, f)
	waitCurator(t, f)
	if curateRuns(t, f)[0].Status != "failed" || lessonFile(t, f, "digest.md") != before {
		t.Fatal("publication failure lost current edition")
	}
	entries, err := os.ReadDir(f.e.lessonsDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatal("left staged output")
		}
	}
}
