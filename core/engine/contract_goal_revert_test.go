package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestGoalRevert(t *testing.T) {
	t.Parallel()
	t.Run("capture_sync", parallelFixtureBubble(func(t *testing.T) { checkRevertCapture(t, false) }))
	t.Run("conflict_round", parallelFixtureBubble(func(t *testing.T) { checkRevertCapture(t, true) }))
	t.Run("after_prepare", checkRevertAdoption)
	t.Run("invalid_range", checkRevertInvalidRange)
	t.Run("prerequisite_chain", parallelFixtureBubble(checkRevertPrerequisiteChain))
}

func revertFixture(t *testing.T) (*fixture, string, string) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"base.txt"}, Reverts: "source/t1"}}, nil)
	from := f.base
	to := f.commit(map[string]string{"base.txt": "landed\n"})
	registerRevertSource(t, f, to, `{"expected_old":"`+from+`","new":"`+to+`"}`)
	return f, from, to
}

func registerRevertSource(t *testing.T, f *fixture, to, result string) {
	r := graph.TaskRef{GoalID: "source", ID: "t1"}
	if err := f.db.AddGoal(f.ctx, graph.Goal{ID: r.GoalID, Title: "Source", Spec: "Source"}, []graph.Task{{GoalID: r.GoalID, ID: r.ID, Title: "Task", Spec: "Task", Touches: []string{"base.txt"}, Status: graph.Pending}}, nil); err != nil {
		t.Fatal(err)
	}
	recordRevertLanding(t, f, r, to, result)
}

func recordRevertLanding(t *testing.T, f *fixture, r graph.TaskRef, to, result string) {
	t.Helper()
	for _, event := range []graph.Event{{Kind: graph.DependenciesDone, AllDependenciesDone: true}, {Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: to}} {
		task, err := f.db.Task(f.ctx, r)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := graph.Next(task, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.ApplyTransition(f.ctx, r, tr, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if result == "" {
		return
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: r.GoalID, TaskID: r.ID, Attempt: 1, Round: 1, Stage: "merge", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", result, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
}

func revertPrerequisiteFixture(t *testing.T) (*fixture, string, string) {
	t.Helper()
	f := newFixture(t, []graph.Task{
		{ID: "first", Touches: []string{"base.txt"}, Reverts: "source/t2"},
		{ID: "t1", Touches: []string{"base.txt"}, Reverts: "source/t1"},
		{ID: "wait", Touches: []string{"wait.txt"}},
	}, []graph.Edge{{From: "first", To: "t1"}})
	addExecutionGoal(t, f, "source", []graph.Task{
		{ID: "t1", Touches: []string{"base.txt"}}, {ID: "t2", Touches: []string{"base.txt"}},
	}, nil)
	older := f.commit(map[string]string{"base.txt": "older landing\n"})
	newer := f.commit(map[string]string{"base.txt": "newer landing\n"})
	recordRevertLanding(t, f, graph.TaskRef{GoalID: "source", ID: "t1"}, older, `{"expected_old":"`+f.base+`","new":"`+older+`"}`)
	recordRevertLanding(t, f, graph.TaskRef{GoalID: "source", ID: "t2"}, newer, `{"expected_old":"`+older+`","new":"`+newer+`"}`)
	first := f.commit(map[string]string{"base.txt": "older landing\n"})
	recordRevertLanding(t, f, graph.TaskRef{GoalID: f.goalID, ID: "first"}, first, "")
	f.moveMain(first)
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "g1/t1")
	return f, older, first
}

func checkRevertPrerequisiteChain(t *testing.T) {
	f, base, first := revertPrerequisiteFixture(t)
	entered, _ := holdControlTask(f, "t1")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	assertRevertPrepare(t, f, 1, base)
	included, err := f.git.IsAncestor(f.ctx, first, base)
	designOK(t, err)
	if included {
		t.Fatal("fixture base already contains the first revert landing")
	}

	key := taskKey{f.goalID, "t1"}
	j := f.e.active[key]
	f.tick()
	if task := f.task("t1"); task.Attempt != 1 || task.Status != graph.Running || f.e.active[key] != j || j.userStop || j.restartStop {
		t.Fatalf("done revert prerequisite stopped attempt 1: %+v; %s", task, f.runSummary())
	}
	for _, run := range f.runs("t1") {
		if run.Status == "interrupted" {
			t.Fatal("done revert prerequisite interrupted a run", run)
		}
	}

	addPrerequisite(t, f)
	f.tick()
	awaitAttempt(f, j)
	f.tick()
	assertPrerequisiteRestart(t, f, 2, graph.Pending)
	implements := runsAt(f.runs("t1"), "implement")
	if len(implements) != 1 || implements[0].Status != "interrupted" {
		t.Fatal("unfinished prerequisite did not interrupt implement", implements)
	}

	landPrerequisite(t, f, f.commit(map[string]string{"wait.txt": "landed\n"}))
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	assertRevertPrepare(t, f, 2, base)
}

func assertRevertPrepare(t *testing.T, f *fixture, attempt int, base string) {
	t.Helper()
	prepares := runsAt(f.runs("t1"), "prepare")
	if len(prepares) != attempt {
		t.Fatalf("want one prepare per attempt through attempt %d: %+v", attempt, prepares)
	}
	last := prepares[attempt-1]
	if last.Attempt != attempt || last.Status != "succeeded" || resumeBase(last) != base {
		t.Fatalf("attempt %d did not prepare at revert base %s: %+v", attempt, base, last)
	}
}

func checkRevertCapture(t *testing.T, conflict bool) {

	f, _, to := revertFixture(t)
	later := map[string]string{"later.txt": "later\n"}
	if conflict {
		later["base.txt"] = "later edit\n"
	}
	main := f.commit(later)
	f.moveMain(main)
	seen := make(chan string, 1)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		path, head, err := revertWorktree(t, f)
		if n == 0 {
			defer func() { seen <- head }()
		}
		if err != nil {
			return codex.Response{}, err
		}
		if n == 0 {
			requireText(t, req.Items[0].Text, "base_commit: "+to)
			parents, err := f.git.CommitParents(f.ctx, head)
			if err != nil {
				t.Error(err)
				return codex.Response{}, err
			}
			data, err := f.git.FileAt(f.ctx, head, "base.txt")
			if err != nil {
				t.Error(err)
				return codex.Response{}, err
			}
			if !reflect.DeepEqual(parents, []string{to}) || string(data) != "base\n" {
				t.Error("prepare did not start at the inverse tree with parent N")
			}
			return submitMergedFix(), nil
		}
		requireText(t, requestText(req), "# Merge conflict", "base.txt")
		if !conflict || !f.git.PendingMerge(f.ctx, path) {
			t.Error("not an ordinary pending conflict round")
		}
		return writeSubmit("base.txt", "resolved revert\n"), nil
	})
	f.done()
	r := awaitSignal(t, f.waitCtx, seen)
	checkRevertSync(t, f, r, to, main)
	checkRevertLanding(t, f, conflict, main)
	checkRevertSource(t, f, to)
}

func revertWorktree(t *testing.T, f *fixture) (string, string, error) {
	rows, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: f.goalID, ID: "t1"}, nil)
	prepares := runsAt(rows, "prepare")
	if err != nil || len(prepares) == 0 {
		err := fmt.Errorf("prepare run missing: %v", err)
		t.Error(err)
		return "", "", err
	}
	path := prepares[len(prepares)-1].Worktree
	head, err := f.git.WorktreeHead(f.ctx, path)
	if err != nil {
		t.Error(err)
	}
	return path, head, err
}

func checkRevertSync(t *testing.T, f *fixture, r, to, main string) {
	captures := runsAt(f.runs("t1"), "capture")
	if len(captures) == 0 {
		t.Fatal("no capture run")
	}
	var value attemptRunResult
	if err := json.Unmarshal([]byte(normalizeResult(captures[0].Result)), &value); err != nil {
		t.Fatal(err)
	}
	if captures[0].BaseCommit != to {
		t.Fatalf("no-change submit did not start at N: %+v", captures[0])
	}
	if value.Synced != nil {
		if value.Synced.Base != main {
			t.Fatalf("no-change submit did not sync R from N to main: %+v", value.Synced)
		}
		included, err := f.git.IsAncestor(f.ctx, r, value.Synced.Candidate)
		if err != nil || !included {
			t.Fatalf("synced candidate lost R: %+v %v", value.Synced, err)
		}
		return
	}
	next := conflictContinue(captures[0])
	if next == nil || next.Base != main || next.PreviousBase != to || next.PreviousCandidate != r {
		t.Fatalf("no-change submit did not attempt the sync from N to main: %+v", captures[0].Result)
	}
}

func checkRevertLanding(t *testing.T, f *fixture, conflict bool, main string) {
	captures := runsAt(f.runs("t1"), "capture")
	if conflict {
		if len(captures) != 2 || captures[0].Failure != graph.MergeConflict || conflictContinue(captures[0]) == nil || f.fileAt(f.remoteHead(), "base.txt") != "resolved revert\n" {
			t.Fatalf("conflict not resolved in place: %+v", captures)
		}
	} else {
		var value attemptRunResult
		if err := json.Unmarshal([]byte(captures[0].Result), &value); err != nil || value.Synced == nil || value.Synced.Base != main {
			t.Fatalf("capture sync missing: %s %v", captures[0].Result, err)
		}
		if f.fileAt(f.remoteHead(), "base.txt") != "base\n" {
			t.Fatal("landing was not removed")
		}
	}
	if f.fileAt(f.remoteHead(), "later.txt") != "later\n" || f.task("t1").Attempt != 1 || len(runsAt(f.runs("t1"), "review")) != 1 || len(runsAt(f.runs("t1"), "gate")) != 1 {
		t.Fatal("later main change, attempt or ordinary gate/review was lost")
	}
}

func checkRevertSource(t *testing.T, f *fixture, to string) {
	source, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "source", ID: "t1"})
	if err != nil || source.Status != graph.Done || source.MergedCommit != to {
		t.Fatalf("source task changed: %+v %v", source, err)
	}
}

func checkRevertAdoption(t *testing.T) { t.Parallel(); synctest.Test(t, bubblecheckRevertAdoption) }

func bubblecheckRevertAdoption(t *testing.T) {

	f, _, to := revertFixture(t)
	continueAttemptChoices(t, f)
	f.moveMain(to)
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	r := f.treeHead(a.worktree)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	// A completed prepare with no capture restarts the same attempt from implement in that worktree.
	prior, err := f.e.resume(f.ctx, f.task("t1"))
	if err != nil || prior == nil || prior.entry != "implement" {
		t.Fatalf("prepare restart entry = %+v %v", prior, err)
	}
	if prior.worktree != a.worktree || f.treeHead(prior.worktree) != r {
		t.Fatalf("prepare restart lost the inverse worktree: %s != %s", f.treeHead(prior.worktree), r)
	}
	if task := f.task("t1"); task.Status != graph.Running || task.Attempt != 1 {
		t.Fatalf("prepare restart changed the attempt: %+v", task)
	}
	seen := make(chan string, 4)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		_, head, err := revertWorktree(t, f)
		seen <- head
		if err != nil {
			return codex.Response{}, err
		}
		return submitMergedFix(), nil
	})
	f.done()
	if head := awaitSignal(t, f.waitCtx, seen); head != r {
		t.Fatalf("inverse commit replaced: %s != %s", head, r)
	}
	if len(f.calls("RevertCommit")) != 1 || f.fileAt(f.remoteHead(), "base.txt") != "base\n" {
		t.Fatal("adoption recreated or lost the inverse")
	}
	prepares := runsAt(f.runs("t1"), "prepare")
	requireText(t, prepares[len(prepares)-1].Result, r)
}

func casePublishedRanges(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"absent", "published", "unchanged", "mismatch"} {
		t.Run(kind, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, oneTask(), nil)
			from, to := f.base, f.commit(map[string]string{"base.txt": "landed\n"})
			if kind == "unchanged" {
				from = to
			}
			newCommit := to
			if kind == "mismatch" {
				newCommit = from
			}
			result := `{"expected_old":"` + from + `","new":"` + newCommit + `"}`
			if kind == "absent" {
				result = ""
			}
			registerRevertSource(t, f, to, result)
			task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "source", ID: "t1"})
			if err != nil {
				t.Fatal(err)
			}
			span, found, err := MergeRange(f.ctx, f.db, task)
			if (err != nil) != (kind == "mismatch") || found != (kind == "published" || kind == "unchanged") {
				t.Fatalf("range = %+v %t %v", span, found, err)
			}
			if found && (span.From != from || span.To != to) {
				t.Fatalf("wrong publication range: %+v", span)
			}
			_, _, reviewErr := f.e.goalReviewPacket(f.ctx, graph.Goal{ID: "source"}, graph.Task{GoalID: "source", ID: "goal-review", GoalReview: true}, to)
			if (reviewErr != nil) != (kind == "absent" || kind == "mismatch") {
				t.Fatalf("Goal review range validation: %v", reviewErr)
			}
		}))
	}
}

func checkRevertInvalidRange(t *testing.T) {
	t.Parallel()
	for _, result := range []string{"", `{`, `{"expected_old":"bad","new":"bad"}`} {
		t.Run(result, parallelFixtureBubble(func(t *testing.T) {

			f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"base.txt"}, Reverts: "source/t1"}}, nil)
			registerRevertSource(t, f, f.base, result)
			task := f.task("t1")
			task.Attempt = 1
			a := f.e.newAttempt(task, nil)
			if err := f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }); err == nil {
				t.Fatal("prepare accepted absent or invalid range")
			}
			if _, err := os.Stat(a.worktree); !os.IsNotExist(err) || len(f.calls("RevertCommit")) != 0 {
				t.Fatal("invalid range made a worktree or inverse commit")
			}
		}))
	}
}
