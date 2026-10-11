package engine

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/release"
	"github.com/almightie0214/igor-theora/core/store"
)

func landRunForTask(t *testing.T, f *fixture, kind string) *release.Run {
	main := f.base
	needs := "fix"
	head := f.task("t1").MergedCommit
	if kind == "sync" {
		main, needs = moveRemoteMain(f, "t1.txt"), "sync"
	}
	value := &release.Result{Goal: "g1", Main: main, Head: head, Needs: needs, Files: []string{"t1.txt"}}
	if kind == "review" {
		value.Findings = []agent.Finding{{Severity: "blocking", File: "t1.txt", Summary: "Check behavior", Reason: "Needs evidence"}}
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Round: 1, Stage: "land", BaseCommit: f.base, CandidateCommit: head, Worktree: f.e.releaser().Path(), StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	r := &release.Run{Task: f.task("t1"), RunID: id, Round: 1, Base: f.base, Candidate: head, Result: value, Usage: store.Usage{Input: 17, Output: 5, CachedInput: 3}, Worktree: f.e.releaser().Path()}
	r.GateOutput = "gate failure before reset"
	return r
}

func plannedLand(t *testing.T, f *fixture, kind string) (*release.Run, *graph.Task) {
	r := landRunForTask(t, f, kind)
	task, err := (releaseHost{f.e}).planTask(f.ctx, r, r.GateOutput)
	if err != nil || task == nil {
		t.Fatalf("plan: %+v %v", task, err)
	}
	return r, task
}

func reopenLand(t *testing.T, f *fixture) {
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.db, f.deps.Store = db, db
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
}

func checkLandOrigin(t *testing.T, f *fixture, r *release.Run, task *graph.Task) {
	rows := releaseRuns(f)
	if len(rows) != 1 || rows[0].Result == "" || rows[0].Usage != r.Usage {
		t.Fatalf("missing durable result/usage: %+v", rows)
	}
	value := releaseValue(t, rows[0])
	if !reflect.DeepEqual(value, *r.Result) {
		t.Fatalf("result changed: %+v want %+v", value, *r.Result)
	}
	tasks, err := f.db.Tasks(f.ctx, "g1")
	if err != nil || len(tasks) != 2 {
		t.Fatalf("addition duplicated: %+v %v", tasks, err)
	}
	source, err := f.e.taskLand(f.ctx, f.task(task.ID))
	if err != nil || source == nil || !reflect.DeepEqual(source, r.Result) {
		t.Fatalf("source lost: %+v %v", source, err)
	}
	count, err := f.e.landFixCount(f.ctx, tasks)
	want := 1
	if r.Result.Needs == "sync" {
		want = 0
	}
	if err != nil || count != want {
		t.Fatalf("fix count %d want %d: %v", count, want, err)
	}
	if !reflect.DeepEqual(f.task(task.ID).Touches, task.Touches) {
		t.Fatal("Task touches changed")
	}
}

func scriptAfterLandReset(t *testing.T, f *fixture, r *release.Run, kind string) {
	if kind == "sync" {
		f.provider.set("sync-1/implementer", syncScript(t, f, "implemented\nexternal main change\n"))
		f.provider.set("sync-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
			requireText(t, req.Items[0].Text, "Goal head: "+r.Result.Head, "main: "+r.Result.Main, "충돌 파일:\nt1.txt")
			if n == 0 {
				return response(syncDiffCall("head", r.Result.Head, "t1.txt"), syncDiffCall("main", r.Result.Main, "t1.txt")), nil
			}
			requireText(t, syncDiffOutput(t, req, "head"), "+external main change")
			requireText(t, syncDiffOutput(t, req, "main"), "+implemented")
			return passReview(), nil
		})
		return
	}
	f.provider.set("fix-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		text := requestText(req)
		if kind == "review" {
			requireText(t, text, "# Findings\n", "1. {", "Check behavior")
			if n == 0 {
				return response(toolCall("submit", map[string]any{"summary": "Missing dispositions", "tests_run": []string{}, "dispositions": []any{}})), nil
			}
			requireText(t, landRequestText(req), "dispositions must cover every finding exactly once")
			return findingSubmit(), nil
		}
		requireText(t, text, "gate failure before reset")
		if strings.Contains(text, "\n# Findings\n") {
			t.Error("gate fix acquired findings")
		}
		return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "fixed after reset\n"}), toolCall("submit", map[string]any{"summary": "Fix gate after reset", "tests_run": []string{}, "dispositions": []any{}})), nil
	})
	if kind == "review" {
		f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			requireText(t, req.Items[0].Text, "# Prior findings", "Check behavior", "Dispositions:", "Changed the failing file and tested")
			return passReview(1), nil
		})
	}
}

func TestLandTaskAdditionSurvivesResetAtEachWrite(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"review", "gate", "sync"} {
		for _, cut := range []string{"note", "task", "result"} {
			t.Run(kind+"_"+cut, func(t *testing.T) {
				t.Parallel()

				f := newFixture(t, oneTask(), nil)
				prepareRelease(f)
				r, task := plannedLand(t, f, kind)
				if cut == "task" {
					// Construct the reported cut: Task exists but source result is still empty.
					if err := f.db.AddTask(f.ctx, "g1", *task); err != nil {
						t.Fatal(err)
					}
					if rows := releaseRuns(f); len(rows) != 1 || rows[0].Result != "" {
						t.Fatalf("not the requested cut: %+v", rows)
					}
				}
				if cut == "result" {
					data, err := json.Marshal(r.Result)
					if err != nil {
						t.Fatal(err)
					}
					if err := f.db.FinishRun(f.ctx, r.RunID, "succeeded", "", string(data), r.Usage, f.clock.Now()); err != nil {
						t.Fatal(err)
					}
				}
				// Reopen storage twice: both unfinished initialization and completed reset.
				reopenLand(t, f)
				reopenLand(t, f)
				checkLandOrigin(t, f, r, task)
				scriptAfterLandReset(t, f, r, kind)
				f.done()
				if kind == "review" && f.provider.count("fix-1/implementer") != 2 {
					t.Fatal("round 1 accepted empty dispositions")
				}
				if kind == "sync" && f.provider.count("sync-1/implementer") != 1 {
					t.Fatal("reset sync skipped preparation/request")
				}
				enableRelease(f)
				f.until(func() bool { goal, err := f.db.Goal(f.ctx, "g1"); return err == nil && goal.LandedCommit != "" })
				f.waitJobs()
			})
		}
	}
}
