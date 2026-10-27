package engine

import (
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"strings"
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
			if err := f.e.recordTaskGit(f.ctx, first); err != nil {
				t.Fatal(err)
			}
			a := restartSync(t, f)
			if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
				t.Fatal(err)
			}
			note := readHeadSync(syncEvents(t, f, a.runID))
			after, _ := os.ReadFile(path)
			checkUntouchedSync(t, note, state, a.base, first.base, string(before), string(after))
			checkUnmergedNotice(t, a.feedback, state, first.base, head)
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

func checkUnmergedNotice(t *testing.T, text, outcome, from, to string) {
	requireText(t, text, "통합 head `"+to+"`가 이 worktree에 병합되지 않았다 (`"+outcome+"`)",
		"base는 `"+from+"` 그대로", "선행 Task 변경은 worktree에 없을 수 있다",
		"다시 prepare·동기화를 요청하지 말고", "작업을 마쳐 submit하라", "capture", "merge",
		"그때의 통합 head", "같은 attempt의 충돌 round", "선행 변경이 필요한 검사는 그 뒤 확인한다")
	if strings.Contains(text, "head를 이 worktree에 병합했다") {
		t.Error("unmerged head described as merged")
	}
	pending := "진행 중인 병합이 있으니 충돌 표식을 풀어 그 병합을 먼저 마친다"
	if strings.Contains(text, pending) != (outcome == "pending_merge") {
		t.Errorf("pending merge instruction does not match %s: %s", outcome, text)
	}
	if outcome == "pending_merge" {
		requireText(t, text, "표식이 남으면 capture가 commit 전에 `conflict_unresolved` round로 돌려보낸다")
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
