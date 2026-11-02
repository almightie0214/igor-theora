package engine

import (
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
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
	a, err := f.e.resume(f.ctx, f.task("t1"))
	if err != nil || a == nil {
		t.Fatalf("restart: %v %+v", err, a)
	}
	return a
}
