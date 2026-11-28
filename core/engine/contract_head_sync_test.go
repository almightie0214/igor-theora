package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
)

func configureSyncFixture(t *testing.T, f *fixture) *fixture {
	t.Helper()
	f.setGate([]string{"go", "test", "./..."})
	f.e.deps.Gate = &mergedCheck{f: f, failures: map[int]gate.CommandResult{}}
	return f
}

func moveSyncHead(f *fixture, path, content string) string {
	f.write(path, content)
	f.commit(nil)
	f.moveMain("HEAD")
	return f.head()
}

func caseOpeningSyncLeavesWorktree(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"conflict", "dirty", "pending_merge"} {
		t.Run(state, parallelFixtureBubble(func(t *testing.T) { checkOpeningSyncLeavesWorktree(t, state) }))
	}
}

type syncWorktree struct {
	path, candidate string
	before          string
	dirty, pending  bool
}

// leaveWorktree prepares the task worktree in the state the head sync must refuse to touch.
func leaveWorktree(t *testing.T, f *fixture, a *attemptState, file, state, head string) syncWorktree {
	t.Helper()
	path := filepath.Join(a.worktree, file)
	if err := os.WriteFile(path, []byte("candidate\n"), 0600); err != nil {
		t.Fatal(err)
	}
	candidate, err := f.git.Capture(f.ctx, a.worktree, gitops.Message{Summary: "candidate", Task: "G-1/T-1", Attempt: 1, Round: 1})
	if err != nil {
		t.Fatal(err)
	}
	if state == "dirty" {
		if err := os.WriteFile(path, []byte("editing\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if state == "pending_merge" {
		if _, err := f.git.MergeHead(f.ctx, a.worktree, head); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dirty, err := f.git.Dirty(f.ctx, a.worktree)
	if err != nil {
		t.Fatal(err)
	}
	return syncWorktree{path: path, candidate: candidate, before: string(before), dirty: dirty, pending: f.git.PendingMerge(f.ctx, a.worktree)}
}

// A worktree the engine must not sync is left as it is, and the notice names the head it skipped.
func checkOpeningSyncLeavesWorktree(t *testing.T, state string) {
	f := configureSyncFixture(t, newFixture(t, oneTask(), nil))
	_, a := seedRestartAttempt(t, f)
	head := moveSyncHead(f, "base.txt", "upstream\n")
	worktree := leaveWorktree(t, f, a, "base.txt", state, head)
	repo, err := f.e.repo(f.ctx, a.branch)
	if err != nil {
		t.Fatal(err)
	}
	note, err := f.e.inspectHead(f.ctx, repo, head, a.worktree, a.base)
	if err != nil || note == nil || note.Outcome != state {
		t.Fatalf("inspectHead(%s) = %+v %v", state, note, err)
	}
	checkUnmergedNotice(t, headSyncText(*note), state, a.base, head)
	after, err := os.ReadFile(worktree.path)
	if err != nil || string(after) != worktree.before {
		t.Fatalf("worktree changed: %q %v", after, err)
	}
	dirty, err := f.git.Dirty(f.ctx, a.worktree)
	if err != nil {
		t.Fatal(err)
	}
	if dirty != worktree.dirty || f.git.PendingMerge(f.ctx, a.worktree) != worktree.pending || f.treeHead(a.worktree) != worktree.candidate {
		t.Fatal("git state changed")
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
