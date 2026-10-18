package engine

import (
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"testing"
)

func syncFixture(t *testing.T) (*fixture, *mergedCheck) {
	f := newFixture(t, oneTask(), nil)
	return configureSyncFixture(f)
}

func configureSyncFixture(f *fixture) (*fixture, *mergedCheck) {
	f.setGate([]string{"go", "test", "./..."})
	g := &mergedCheck{f: f, failures: map[int]gate.CommandResult{}}
	f.e.deps.Gate = g
	return f, g
}

func moveSyncHead(f *fixture, path, content string) string {
	f.write(path, content)
	f.commit(nil)
	f.moveMain("HEAD")
	return f.head()
}

func syncEvents(t *testing.T, f *fixture, id int64) []store.Event {
	events, err := f.db.Events(f.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func caseRestartSyncConflictLeavesWorktree(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"conflict", "dirty", "pending_merge"} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			f, _ := syncFixture(t)
			_, first := seedRestartAttempt(t, f)
			path := filepath.Join(first.worktree, "base.txt")
			if err := os.WriteFile(path, []byte("candidate\n"), 0600); err != nil {
				t.Fatal(err)
			}
			candidate, err := f.git.Capture(f.ctx, first.worktree, gitops.Message{Summary: "candidate", Task: "g1/t1", Attempt: 1, Round: 1})
			if err != nil {
				t.Fatal(err)
			}
			head := moveSyncHead(f, "base.txt", "upstream\n")
			if state == "dirty" {
				if err := os.WriteFile(path, []byte("editing\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if state == "pending_merge" {
				if _, err := f.git.MergeHead(f.ctx, first.worktree, head); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(path)
			dirty, err := f.git.Dirty(f.ctx, first.worktree)
			if err != nil {
				t.Fatal(err)
			}
			pending := f.git.PendingMerge(f.ctx, first.worktree)
			a := restartSync(t, f)
			if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
				t.Fatal(err)
			}
			note := readHeadSync(syncEvents(t, f, a.runID))
			after, _ := os.ReadFile(path)
			checkUntouchedSync(t, note, state, a.base, first.base, string(before), string(after))
			afterDirty, err := f.git.Dirty(f.ctx, a.worktree)
			if err != nil {
				t.Fatal(err)
			}
			if afterDirty != dirty || f.git.PendingMerge(f.ctx, a.worktree) != pending || f.treeHead(a.worktree) != candidate {
				t.Fatal("git state changed")
			}
			if state == "conflict" {
				checkDelayedConflict(t, f, a)
			}
		})
	}
}

func restartSync(t *testing.T, f *fixture) *attemptState {
	if err := f.e.interruptOpenRuns(f.ctx, f.task("t1")); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	a, err := f.e.restartAttempt(f.ctx, f.task("t1"))
	if err != nil || a == nil {
		t.Fatalf("restart: %v %+v", err, a)
	}
	return a
}
