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
)

func TestConflictRoundBudgetGrant(t *testing.T) {
	t.Parallel()
	f, _ := newConflictFixture(t)
	a := seedConflictBoundary(t, f)
	seedConflictStop(t, f, a, "after_request")
	partial := "partially resolved\n"
	if err := os.WriteFile(filepath.Join(a.worktree, "base.txt"), []byte(partial), 0600); err != nil {
		t.Fatal(err)
	}
	stopBudget(t, f, a)
	if !f.git.PendingMerge(f.ctx, a.worktree) {
		t.Fatal("budget block aborted merge")
	}
	if data, err := os.ReadFile(filepath.Join(a.worktree, "base.txt")); err != nil || string(data) != partial {
		t.Fatalf("partial resolution: %q %v", data, err)
	}
	a = grantBudget(t, f, "finish conflict resolution")
	if a.round != 2 || a.task.Attempt != 1 || a.conflictTree == nil {
		t.Fatalf("lost conflict round: %+v", a)
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a.task = f.task("t1")
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !strings.Contains(itemsText(req.Items), "Operator: budget granted — finish conflict resolution") {
			t.Errorf("grant lost over restart: %s", itemsText(req.Items))
		}
		if !f.git.PendingMerge(f.ctx, a.worktree) {
			t.Error("restart lost MERGE_HEAD")
		}
		return writeSubmit("base.txt", "resolved\n"), nil
	})
	f.done()
	if f.task("t1").Attempt != 1 || f.gitCmd("show", "fixture/main:base.txt") != "resolved" {
		t.Fatal("conflict grant did not complete same attempt")
	}
}

func TestConflictRoundBudgetRetry(t *testing.T) {
	t.Parallel()
	for _, closed := range []bool{false, true} {
		t.Run(map[bool]string{false: "maestro retry", true: "closed restart human retry update"}[closed], func(t *testing.T) {
			t.Parallel()
			f, _ := newConflictFixture(t)
			a := seedConflictBoundary(t, f)
			next := a.conflictTree.Next
			seedConflictStop(t, f, a, "after_request")
			data, err := os.ReadFile(filepath.Join(a.worktree, "base.txt"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(a.worktree, "markers.txt"), data, 0600); err != nil {
				t.Fatal(err)
			}
			stopBudget(t, f, a)
			if !f.git.PendingMerge(f.ctx, a.worktree) {
				t.Fatal("budget block did not keep pending merge")
			}
			retryConflictBudget(t, f, closed)
			f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
			fresh := f.e.newAttempt(f.task("t1"), nil)
			if err := f.e.stage(f.ctx, fresh, "prepare", func() error { return f.e.prepare(f.ctx, fresh) }); err != nil {
				t.Fatal(err)
			}
			checkAbortedBudgetTree(t, f, fresh, next)
		})
	}
}

func retryConflictBudget(t *testing.T, f *fixture, closed bool) {
	by := "maestro"
	task := f.task("t1")
	task.Spec = "changed direction"
	data, err := json.Marshal(map[string]any{"id": "g1", "title": "Fixture", "spec": "updated", "tasks": []map[string]any{{"id": task.ID, "title": task.Title, "spec": task.Spec, "touches": task.Touches}}})
	if err != nil {
		t.Fatal(err)
	}
	if closed {
		if _, err := f.db.CloseGoal(f.ctx, "g1", "split later", "maestro"); err != nil {
			t.Fatal(err)
		}
		f.e = New(f.e.deps)
		if err := f.e.Reset(f.ctx); err != nil {
			t.Fatal(err)
		}
		before := f.task("t1")
		runs := f.runs("t1")
		if _, err := f.db.UpdateGoal(f.ctx, data, "human"); err == nil || !strings.Contains(err.Error(), "goal_completed") {
			t.Fatalf("closed update: %v", err)
		}
		if !reflect.DeepEqual(f.task("t1"), before) || !reflect.DeepEqual(f.runs("t1"), runs) {
			t.Fatal("rejected update changed state")
		}
		by = "human"
	}
	if err := f.db.Retry(f.ctx, ref(f.task("t1")), by, "different approach"); err != nil {
		t.Fatal(err)
	}
	if closed {
		if _, err := f.db.UpdateGoal(f.ctx, data, "human"); err != nil {
			t.Fatal(err)
		}
	}
}

func checkAbortedBudgetTree(t *testing.T, f *fixture, fresh *attemptState, next mergedNext) {
	if f.git.PendingMerge(f.ctx, fresh.worktree) {
		t.Fatal("pending merge carried to new attempt")
	}
	if fresh.base != next.PreviousBase {
		t.Fatalf("base after abort %s want %s", fresh.base, next.PreviousBase)
	}
	head, err := f.git.WorktreeHead(f.ctx, fresh.worktree)
	if err != nil || head != next.PreviousCandidate {
		t.Fatalf("candidate after abort %s want %s %v", head, next.PreviousCandidate, err)
	}
	files := f.gitCmd("-C", fresh.worktree, "ls-tree", "-r", "--name-only", "HEAD")
	if strings.Contains(files, "markers.txt") {
		t.Fatal("marker copy entered commit")
	}
	body, err := os.ReadFile(filepath.Join(fresh.worktree, "base.txt"))
	if err != nil || strings.Contains(string(body), "<<<<<<<") {
		t.Fatalf("markers carried: %q %v", body, err)
	}
	if _, err := os.Stat(filepath.Join(fresh.worktree, "markers.txt")); !os.IsNotExist(err) {
		t.Fatalf("marker copy remained: %v", err)
	}
}
