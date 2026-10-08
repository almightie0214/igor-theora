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
	f.until(func() bool { return f.task("t1").Status == graph.Blocked })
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
			if task.Attempt != 1 || !strings.HasPrefix(task.BlockedReason, "needs_input: main checkout dirty: ") || !strings.Contains(task.BlockedReason, path) {
				t.Fatalf("task: %+v", task)
			}
			merges := runsAt(f.runs("t1"), "merge")
			var result mergeResult
			if len(merges) != 1 {
				t.Fatal(merges)
			}
			if err := json.Unmarshal([]byte(merges[0].Result), &result); err != nil {
				t.Fatal(err)
			}
			if merges[0].Failure != graph.NeedsInput || result.Reason != "main_checkout_dirty" || !reflect.DeepEqual(result.Files, []string{path}) {
				t.Fatalf("run: %+v result: %+v", merges[0], result)
			}
			if f.gitCmd("rev-parse", "main") != f.base {
				t.Fatal("branch advanced")
			}
			if _, err := os.Stat(merges[0].Worktree); err != nil {
				t.Fatal(err)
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
			answerMerge(t, f, " StAsH ")
			f.done()
			if f.task("t1").Attempt != 1 {
				t.Fatal("attempt changed")
			}
			if got := f.gitCmd("stash", "list"); strings.Count(got, "stash@{") != 1 || !strings.Contains(got, "theora g1/t1 a1") {
				t.Fatal(got)
			}
			if f.gitCmd("status", "--porcelain") != "" {
				t.Fatal("stash did not clear user checkout")
			}
			path, commit := "t1.txt", "stash@{0}^3"
			if tracked {
				path, commit = "base.txt", "stash@{0}"
			}
			if got := f.gitCmd("show", commit+":"+path); got != "operator changes" {
				t.Fatal(got)
			}
			checkMergeOnly(t, f, 1, 2)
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
			// Maestro runs may follow the closed merge before a human answers.
			f.until(func() bool { return len(runsAt(f.runs("t1"), "maestro")) > 0 })
			f.waitJobs()
			originalHead := f.gitCmd("rev-parse", "main")
			answerMerge(t, f, "try again")
			f.until(func() bool { return f.task("t1").Status == graph.Blocked })
			if f.gitCmd("rev-parse", "main") != originalHead || f.task("t1").Attempt != 1 {
				t.Fatal("failed retry moved head or attempt")
			}
			if err := os.Remove(filepath.Join(f.dir, "t1.txt")); err != nil {
				t.Fatal(err)
			}
			answerMerge(t, f, "cleaned")
			f.done()
			gates := 1
			if moved {
				gates = 4
			}
			checkMergeOnly(t, f, gates, 3)
			if f.task("t1").Attempt != 1 {
				t.Fatal("attempt changed")
			}
			if moved {
				runs := f.runs("t1")
				for _, gate := range runsAt(runs, "gate")[1:] {
					if filepath.Base(gate.Worktree) != "integration" {
						t.Fatal(gate)
					}
					inside := false
					for _, merge := range runsAt(runs, "merge") {
						if gate.ID > merge.ID && !gate.StartedAt.Before(merge.StartedAt) && !gate.FinishedAt.After(merge.FinishedAt) {
							inside = true
						}
					}
					if !inside {
						t.Fatalf("gate outside merge: %+v", gate)
					}
				}
			}
		})
	}
}

func TestMergeAnswerUsesHeadChangedWhileBlocked(t *testing.T) {
	t.Parallel()
	f := newDirtyMerge(t, false, false)
	f.write("external.txt", "human commit while blocked\n")
	f.gitCmd("add", "external.txt")
	f.gitCmd("commit", "-qm", "Human advancement while waiting for answer")
	head := f.gitCmd("rev-parse", "main")
	answerMerge(t, f, "stash")
	f.done()
	checkMergeOnly(t, f, 2, 2)
	merges := runsAt(f.runs("t1"), "merge")
	var result mergeResult
	if err := json.Unmarshal([]byte(merges[1].Result), &result); err != nil {
		t.Fatal(err)
	}
	if result.ExpectedOld != head || f.task("t1").Attempt != 1 {
		t.Fatalf("wrong merge starting head: %+v", result)
	}
	if got := f.gitCmd("show", "main:external.txt"); got != "human commit while blocked" {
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
