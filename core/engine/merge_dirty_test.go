package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestMergeFastForwardsNonOverlappingDirtyTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.write("base.txt", "operator changes\n")
	f.write("untracked.txt", "local\n")
	f.done()
	if task := f.task("t1"); task.Attempt != 1 || task.MergedCommit == f.base {
		t.Fatalf("task: %+v", task)
	}
	for path, want := range map[string]string{"base.txt": "operator changes\n", "untracked.txt": "local\n"} {
		data, err := os.ReadFile(filepath.Join(f.dir, path))
		if err != nil || string(data) != want {
			t.Fatalf("local file %s: %q %v", path, data, err)
		}
	}
	checkMergeOnly(t, f, 1, 1)
	if got := f.gitCmd("status", "--porcelain"); !strings.Contains(got, "base.txt") || !strings.Contains(got, "untracked.txt") {
		t.Fatal(got)
	}
}

func newDirtyMerge(t *testing.T, tracked, moved bool) *fixture {
	f := newFixture(t, oneTask(), nil)
	if tracked {
		f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
			return writeSubmit("base.txt", "candidate\n"), nil
		})
		f.write("base.txt", "operator changes\n")
	} else {
		f.write("t1.txt", "operator changes\n")
	}
	if moved {
		f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
			f.write("external.txt", "external\n")
			f.gitCmd("add", "external.txt")
			f.gitCmd("commit", "-qm", "Independent change")
			return passReview(), nil
		})
	}
	// A dirty project checkout does not block a Goal branch update.
	f.until(func() bool { return f.task("t1").Status == graph.Done })
	return f
}

func TestMergeDirtyCheckoutAsksOperator(t *testing.T) {
	t.Parallel()
	for _, tracked := range []bool{false, true} {
		t.Run(map[bool]string{false: "untracked", true: "tracked"}[tracked], func(t *testing.T) {
			t.Parallel()
			f := newDirtyMerge(t, tracked, false)
			path := "t1.txt"
			if tracked {
				path = "base.txt"
			}
			task := f.task("t1")
			if task.Status != graph.Done || task.Attempt != 1 || task.MergedCommit == f.base {
				t.Fatalf("dirty checkout blocked goal merge: %+v", task)
			}
			if f.gitCmd("rev-parse", "main") != f.base || f.gitCmd("rev-parse", "refs/heads/goal/g1") != task.MergedCommit {
				t.Fatal("project branch moved or goal branch missed the merge")
			}
			data, err := os.ReadFile(filepath.Join(f.dir, path))
			if err != nil || string(data) != "operator changes\n" {
				t.Fatalf("user file: %q %v", data, err)
			}
		})
	}
}

func TestMergeAnswerStashThenFastForward(t *testing.T) {
	t.Parallel()
	for _, tracked := range []bool{false, true} {
		t.Run(map[bool]string{false: "untracked", true: "tracked"}[tracked], func(t *testing.T) {
			t.Parallel()
			f := newDirtyMerge(t, tracked, false)
			if f.task("t1").Attempt != 1 || f.gitCmd("stash", "list") != "" {
				t.Fatal("dirty project checkout was stashed")
			}
			path := "t1.txt"
			if tracked {
				path = "base.txt"
			}
			data, err := os.ReadFile(filepath.Join(f.dir, path))
			if err != nil || string(data) != "operator changes\n" {
				t.Fatalf("user file: %q %v", data, err)
			}
			checkMergeOnly(t, f, 1, 1)
		})
	}
}

func answerMerge(t *testing.T, f *fixture, text string) {
	if err := f.db.Answer(f.ctx, graph.TaskRef{GoalID: "g1", ID: "t1"}, text, "human"); err != nil {
		t.Fatal(err)
	}
}

func checkMergeOnly(t *testing.T, f *fixture, gates, merges int) {
	runs := f.runs("t1")
	for _, stage := range []string{"prepare", "implement", "capture", "review"} {
		if len(runsAt(runs, stage)) != 1 {
			t.Fatalf("unexpected %s runs: %+v", stage, runs)
		}
	}
	if len(runsAt(runs, "gate")) != gates || len(runsAt(runs, "merge")) != merges {
		t.Fatalf("merge/gate runs: %+v", runs)
	}
}

func TestMergeAnswerRetriesFromMergeStage(t *testing.T) {
	t.Parallel()
	for _, moved := range []bool{false, true} {
		t.Run(map[bool]string{false: "same head", true: "advanced head"}[moved], func(t *testing.T) {
			t.Parallel()
			f := newDirtyMerge(t, false, moved)
			if f.task("t1").Status != graph.Done || f.task("t1").Attempt != 1 {
				t.Fatalf("dirty checkout blocked: %+v", f.task("t1"))
			}
			data, err := os.ReadFile(filepath.Join(f.dir, "t1.txt"))
			if err != nil || string(data) != "operator changes\n" {
				t.Fatalf("user file: %q %v", data, err)
			}
			if f.gitCmd("rev-parse", "refs/heads/goal/g1") != f.task("t1").MergedCommit {
				t.Fatal("goal branch missed the merge")
			}
		})
	}
}

func TestMergeAnswerUsesHeadChangedWhileBlocked(t *testing.T) {
	t.Parallel()
	f := newDirtyMerge(t, false, false)
	merged := f.task("t1").MergedCommit
	f.write("external.txt", "human commit while blocked\n")
	f.gitCmd("add", "external.txt")
	f.gitCmd("commit", "-qm", "Human advancement after goal merge")
	if f.gitCmd("rev-parse", "refs/heads/goal/g1") != merged {
		t.Fatal("later project commit rewrote the goal branch")
	}
	if got := f.gitCmd("show", "HEAD:external.txt"); got != "human commit while blocked" {
		t.Fatal(got)
	}
}

func TestMergeAnswerEntryRejectsLaterStage(t *testing.T) {
	t.Parallel()
	at := newClock().Now()
	merge := store.Run{ID: 1, Stage: "merge", Status: "failed", Failure: graph.NeedsInput, StartedAt: at, FinishedAt: at}
	for _, later := range []store.Run{
		{ID: 2, Stage: "implement"},
		{ID: 2, Stage: "gate", Worktree: "task"},
		{ID: 2, Stage: "gate", Worktree: "integration", Status: "running"},
		{ID: 2, Stage: "gate", Worktree: "integration", Status: "succeeded", StartedAt: at, FinishedAt: at.Add(1)},
	} {
		if _, ok := latestAskedMerge([]store.Run{merge, later}, "integration"); ok {
			t.Fatalf("accepted later stage: %+v", later)
		}
	}
}
