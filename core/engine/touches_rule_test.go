package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestGateFixTouchesAreChangedDirs(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("write_file", map[string]any{"path": "a/b/x.go", "content": "package b\n"}), toolCall("write_file", map[string]any{"path": "a/c.go", "content": "package a\n"}), toolCall("write_file", map[string]any{"path": "README.md", "content": "Changed readme\n"}), toolCall("submit", map[string]any{"summary": "Change three paths", "tests_run": []string{}})), nil
	})
	prepareRelease(f)
	r := landRunForTask(t, f, "gate")
	task, err := (releaseHost{f.e}).planTask(f.ctx, r, "failure")
	if err != nil || task == nil || !reflect.DeepEqual(task.Touches, []string{"README.md", "a/", "a/b/"}) {
		t.Fatalf("gate touches: %+v %v", task, err)
	}
}

func TestE2ELandEmptyTouchesEscalates(t *testing.T) {
	// Sequential: Reset and later ticks must observe the same durable empty-touches stop.
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	// Main already has the Goal's tree; a failing head gate has no changed paths.
	head := f.task("t1").MergedCommit
	f.gitCmd("push", "fixture", head+":refs/heads/main")
	f.e.deps.Gate = oneLandFailure{}
	enableRelease(f)
	run := landOnce(f)
	f.waitJobs()
	value := releaseValue(t, run)
	if run.Status != "failed" || run.Failure != graph.InternalError || !value.EmptyTouches || value.AddedTask != "" {
		t.Fatalf("empty touches not failed: %+v", run)
	}
	tasks, err := f.db.Tasks(f.ctx, "g1")
	if err != nil || len(tasks) != 1 {
		t.Fatalf("Task added: %+v %v", tasks, err)
	}
	checkEmptyLandInbox(t, f, run)
	// Reset also observes the durable stop, not just this worker's memory.
	reopenLand(t, f)
	enableRelease(f)
	for n := 0; n < 3; n++ {
		f.tick()
	}
	f.waitJobs()
	if got := len(releaseRuns(f)); got != 1 {
		t.Fatalf("unchanged landing retried: %d", got)
	}
	assertReleaseTreeGone(t, f)
}

func checkEmptyLandInbox(t *testing.T, f *fixture, run store.Run) {
	messages, err := f.db.OperatorMessages(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"})
	if err != nil || len(messages) != 1 || !strings.Contains(messages[0].Payload, "empty_touches") {
		t.Fatalf("inbox: %+v %v", messages, err)
	}
	handed, err := f.db.MaestroHandedOver(f.ctx, run)
	if err != nil || !handed {
		t.Fatalf("not handed over: %v %v", handed, err)
	}
	notices, err := f.db.MaestroNotices(f.ctx, "g1")
	if err != nil || len(notices) != 1 || !notices[0].Limit {
		t.Fatalf("notices: %+v %v", notices, err)
	}
	packet, err := f.e.maestroPacket(f.ctx, f.task("t1"), f.runs("t1"))
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, packet, "empty_touches", "Human decision required")
}

func TestLandEmptyReviewAndSyncTouches(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"review", "sync"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, oneTask(), nil)
			prepareRelease(f)
			r := landRunForTask(t, f, kind)
			r.Result.Files, r.Result.Findings = nil, nil
			if kind == "review" {
				verdict := "changes_requested"
				r.Result.Verdict = &verdict
			}
			if err := (releaseHost{f.e}).Finish(f.ctx, r, nil); err != nil {
				t.Fatal(err)
			}
			run := releaseRuns(f)[0]
			if !releaseValue(t, run).EmptyTouches || run.Status != "failed" {
				t.Fatal(run)
			}
			tasks, err := f.db.Tasks(f.ctx, "g1")
			if err != nil || len(tasks) != 1 {
				t.Fatalf("empty Task added: %+v %v", tasks, err)
			}
		})
	}
}

func TestLandFindingAndConflictTouchesKeepSharedPaths(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.SharedPaths = []string{"docs/", "theora.budget.json"}
	prepareRelease(f)
	for _, kind := range []string{"review", "sync"} {
		r := landRunForTask(t, f, kind)
		want := []string{"docs/a.md", "theora.budget.json"}
		if kind == "review" {
			r.Result.Findings[0].File = want[0]
			r.Result.Findings = append(r.Result.Findings, r.Result.Findings[0])
			r.Result.Findings[1].File = want[1]
		} else {
			r.Result.Files = want
		}
		task, err := (releaseHost{f.e}).planTask(f.ctx, r, "failure")
		if err != nil || task == nil || !reflect.DeepEqual(task.Touches, want) {
			t.Fatalf("%s shared paths changed: %+v %v", kind, task, err)
		}
	}
}

func TestMaestroAddGoalSuggestsTouches(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	name := "docs/suggest.md"
	if err := os.MkdirAll(filepath.Join(f.dir, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.dir, filepath.FromSlash(name)), []byte("spec\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f.gitCmd("add", name)
	f.gitCmd("commit", "-m", "Candidate path")
	// A working-tree-only file must not be suggested.
	if err := os.WriteFile(filepath.Join(f.dir, "untracked.go"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	a := maestroActions{f.ctx, f.e, graph.TaskRef{GoalID: "g1", ID: "t1"}}
	data, err := json.Marshal(map[string]any{"id": "new", "title": "New", "spec": "docs/", "tasks": []map[string]any{{"id": "t", "title": "Task", "spec": "`docs/suggest.md` untracked.go docs/missing.md"}}})
	if err != nil {
		t.Fatal(err)
	}
	err = a.AddGoal(data)
	if err == nil || !strings.Contains(err.Error(), "후보: docs/suggest.md, docs/") || strings.Contains(err.Error(), "untracked.go") || strings.Contains(err.Error(), "missing.md") {
		t.Fatalf("refusal: %v", err)
	}
	goals, err := f.db.Goals(f.ctx)
	if err != nil || len(goals) != 1 {
		t.Fatalf("registered refused Goal: %+v %v", goals, err)
	}
}
