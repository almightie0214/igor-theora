package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConflictRoundCountsExcludeFutureEmptyFix(t *testing.T) {
	t.Parallel()
	for _, kind := range []graph.Failure{graph.GateFailed, graph.ReviewRejected, graph.MergedGateFailed} {
		trigger := store.Run{Stage: "gate", Round: 1, Status: "failed", Failure: kind}
		if kind == graph.ReviewRejected {
			trigger.Stage = "review"
		}
		if kind == graph.MergedGateFailed {
			trigger.Stage, trigger.Result = "merge", `{"continue":{"base":"head","candidate":"merged","gate_run":1}}`
		}
		runs := []store.Run{{Stage: "implement", Round: 1}, trigger, {Stage: "implement", Round: 2, Status: "interrupted"}, {Stage: "implement", Round: 2, Status: "interrupted"}, trigger}
		ordinary, conflicts := roundCounts(runs, 1)
		if ordinary != 1 || conflicts != 0 {
			t.Fatalf("trigger counts %d %d", ordinary, conflicts)
		}
		ordinary, conflicts = roundCounts(runs, 2)
		if ordinary != 2 || conflicts != 0 {
			t.Fatalf("fix counts %d %d", ordinary, conflicts)
		}
	}
}

func TestAbortDropsMovedConflictMarkersBeforeSalvageAndCarry(t *testing.T) {
	t.Parallel()
	for _, move := range []bool{false, true} {
		t.Run(map[bool]string{false: "copied", true: "moved"}[move], func(t *testing.T) {
			t.Parallel()
			f, _ := newConflictFixture(t)
			f.write("tracked.md", "before\n")
			f.gitCmd("add", "tracked.md")
			f.gitCmd("commit", "-qm", "Tracked document")
			f.gitCmd("push", "fixture", "main")
			a := seedConflictBoundary(t, f)
			first := a.conflictTree.Next
			seedConflictStop(t, f, a, "after_request")
			original := filepath.Join(a.worktree, "base.txt")
			content, err := os.ReadFile(original)
			if err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(a.worktree, "copied.md")
			if move {
				err = os.Rename(original, target)
			} else {
				err = os.WriteFile(target, content, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(a.worktree, "tracked.md"), content, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(a.worktree, "keep.md"), []byte("safe edit\n"), 0600); err != nil {
				t.Fatal(err)
			}
			result := f.e.fail(f.ctx, a, &agent.RunError{Failure: string(graph.BudgetExhausted), Budget: "context"})
			if result.err != nil {
				t.Fatal(result.err)
			}
			assertConflictAbort(t, f, a, first)
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatalf("marker copy survived: %v", err)
			}
			patch, err := os.ReadFile(filepath.Join(f.dir, ".theora", "salvage", "g1--t1--a1.patch"))
			if err != nil || !strings.Contains(string(patch), "safe edit") {
				t.Fatalf("safe edit lost: %s %v", patch, err)
			}
			carried, err := f.git.Carry(f.ctx, a.worktree, "g1", "t1", 2)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(f.gitCmd("ls-tree", "-r", "--name-only", carried), "copied.md") {
				t.Fatal("marker copy carried")
			}
			if got := f.gitCmd("show", carried+":tracked.md"); got != "before" {
				t.Fatalf("tracked markers carried: %s", got)
			}
			if got := f.gitCmd("show", carried+":keep.md"); got != "safe edit" {
				t.Fatalf("safe edit not carried: %s", got)
			}
		})
	}
}

func TestConflictImplementCommitKeepsEditsAfterRestart(t *testing.T) {
	t.Parallel()
	for _, markers := range []bool{false, true} {
		t.Run(map[bool]string{false: "edited", true: "markers"}[markers], func(t *testing.T) {
			t.Parallel()
			f, _ := newConflictFixture(t)
			a := seedConflictBoundary(t, f)
			seedConflictStop(t, f, a, "after_request")
			if err := os.WriteFile(filepath.Join(a.worktree, "base.txt"), []byte("resolved\n"), 0600); err != nil {
				t.Fatal(err)
			}
			f.gitCmd("-C", a.worktree, "add", "-A")
			f.gitCmd("-C", a.worktree, "commit", "-qm", "Model finished merge")
			merged := f.gitCmd("-C", a.worktree, "rev-parse", "HEAD")
			body := "extra edit\n"
			if markers {
				body = "<<<<<<< a\nextra edit\n=======\nother edit\n>>>>>>> b\n"
			}
			if err := os.WriteFile(filepath.Join(a.worktree, "extra.md"), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			if err := f.e.interruptOpenRuns(f.ctx, a.task); err != nil {
				t.Fatal(err)
			}
			f.e = New(f.e.deps)
			restored := mustRestartConflict(t, f, a.task)
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 1 {
					requireText(t, req.Items[len(req.Items)-1].Text, "# Restart")
					return submitMergedFix(), nil
				}
				requireText(t, req.Items[len(req.Items)-1].Text, "# Conflict markers left", "extra.md")
				if f.gitCmd("-C", a.worktree, "rev-parse", "HEAD") != merged {
					t.Error("markers committed")
				}
				return writeSubmit("extra.md", "extra edit\n"), nil
			})
			result := f.e.runAttempt(f.ctx, restored, false)
			if result.err != nil || result.event.Kind != graph.AttemptMerged {
				t.Fatalf("result: %+v", result)
			}
			if got := f.gitCmd("show", result.event.Commit+":extra.md"); got != "extra edit" {
				t.Fatal(got)
			}
			if f.provider.count("t1/implementer") != map[bool]int{false: 2, true: 3}[markers] {
				t.Fatal("implement request skipped")
			}
		})
	}
}
