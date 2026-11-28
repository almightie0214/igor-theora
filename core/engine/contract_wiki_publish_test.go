package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestWikiPublish(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"direct", wikiPublishDirect},
		{"moved-head", wikiPublishMoved},
		{"conflict", wikiPublishConflict},
		{"conflict-after-lock", wikiPublishConflictLocked},
		{"human-rename", wikiPublishHuman},
		{"published-before-record", wikiPublishRestart},
		{"backoff", wikiPublishBackoff},
		{"merge-lock", wikiPublishLock},
		{"pending-reset", wikiPublishPendingReset},
		{"worker-lifetime", wikiPublishWorkerLifetime},
		{"publication-without-admission", wikiPublishWithoutAdmission},
		{"judgment-failure", wikiPublishJudgmentFailure},
		{"judgment-cancel", wikiPublishJudgmentCancel},
	} {
		t.Run(row.name, row.run)
	}
}

func newWikiPublish(t *testing.T) (*fixture, store.Run) {
	f := newFixture(t, oneTask(), nil)
	f.done()
	f.waitJobs()
	f.base = f.commit(map[string]string{"docs/wiki/index.md": wikiIndex, "docs/wiki/topic.md": wikiPublishPage(), "theora.gate.json": gateFile(gateArgs("fail"))})
	f.moveMain(f.base)
	f.write(".theora/roles/librarian/agent.md", strings.Repeat("Document current repository knowledge and reasons. ", 180))
	f.deps.Roles.Librarian = Role{Provider: "codex", Model: "librarian", ContextTokens: 166667}
	f.provider.set("wiki/librarian", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			return wikiSubmitPage(wikiIndex), nil
		}
		return response(toolCall("write_file", map[string]any{"path": "docs/wiki/topic.md", "content": wikiPublishEdit(wikiPublishPage(), "Librarian", 0)}), toolCall("submit_wiki", map[string]any{"summary": "Document project"})), nil
	})
	f.e = New(f.deps)
	f.tick()
	run := wikiFinish(t, f)
	if run.Status != "succeeded" {
		t.Fatalf("게시 준비 run 실패: %+v", run)
	}
	return f, run
}

func wikiPublishMain(t *testing.T, f *fixture) string {
	head, err := f.e.goalHead(f.ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	goals, _, err := f.git.WikiHistory(f.ctx, head)
	if err != nil || !goals["G-1"] {
		t.Fatalf("main에서 위키 처리 완료를 볼 수 없음: %v %v", goals, err)
	}
	return head
}

func wikiPublishUnchanged(t *testing.T, f *fixture, count int, runs []store.Run) {
	if f.provider.requestCount() != count || !reflect.DeepEqual(wikiRuns(t, f), runs) || f.e.wiki != nil {
		t.Fatalf("모델/실패 횟수/run 변경: requests=%d runs=%+v", f.provider.requestCount(), wikiRuns(t, f))
	}
}

func wikiPublishDirect(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiPublishDirect) }

func bubblewikiPublishDirect(t *testing.T) {

	f, run := newWikiPublish(t)
	pushes, picks := len(f.calls("PushCommit")), len(f.calls("CherryPickWiki"))
	wikiPublishHeld(t, f, run.ID, true)
	count, runs := f.provider.requestCount(), wikiRuns(t, f)
	f.tick()
	wikiFinish(t, f)
	head := wikiPublishMain(t, f)
	if len(f.calls("PushCommit")) != pushes+1 || len(f.calls("CherryPickWiki")) != picks+1 || f.publishedHead() != head {
		t.Fatal("위키가 cherry-pick 후 main에 직접 push되지 않음")
	}
	if got := f.fileAt(head, "docs/wiki/topic.md"); got != wikiPublishEdit(wikiPublishPage(), "Librarian", 0) {
		t.Fatal("위키 변경 누락", got)
	}
	if !reflect.DeepEqual(f.parents(head), []string{f.base}) {
		t.Fatal("읽은 main 위 게시 아님", f.parents(head), f.base)
	}
	f.tick()
	wikiPublishHeld(t, f, run.ID, false)
	wikiPublishUnchanged(t, f, count, runs)
}

func wikiPublishHeld(t *testing.T, f *fixture, run int64, want bool) {
	g := f.git.(*fakeGit)
	g.state.mu.Lock()
	defer g.state.mu.Unlock()
	held := g.state.branches[fmt.Sprintf("refs/theora-wiki/%d", run)] != ""
	if held != want {
		t.Fatalf("wiki original ref held=%t, want %t", held, want)
	}
}

func wikiPublishMoved(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiPublishMoved) }

func bubblewikiPublishMoved(t *testing.T) {

	f, _ := newWikiPublish(t)
	human := wikiPublishEdit(wikiPublishPage(), "Human", 15)
	moved := f.commit(map[string]string{"docs/wiki/topic.md": human, "outside.txt": "Human outside wiki\n"})
	f.moveMain(moved)
	f.tick()
	wikiFinish(t, f)
	head := wikiPublishMain(t, f)
	want := wikiPublishEdit(human, "Librarian", 0)
	if f.fileAt(head, "docs/wiki/topic.md") != want || f.fileAt(head, "outside.txt") != "Human outside wiki\n" || !reflect.DeepEqual(f.parents(head), []string{moved}) {
		t.Fatal("이동 head의 사람 변경이 보존되지 않음")
	}
}

func wikiPublishConflict(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiPublishConflict) }

func bubblewikiPublishConflict(t *testing.T) {

	f, first := newWikiPublish(t)
	human := wikiPublishEdit(wikiPublishPage(), "Human", 0)
	moved := f.commit(map[string]string{"docs/wiki/topic.md": human})
	f.moveMain(moved)
	f.tick()
	wikiFinish(t, f)
	if string(wikiNotes(t, f, first.ID)["wiki_dropped"]) != "true" || f.publishedHead() != moved || f.fileAt(moved, "docs/wiki/topic.md") != human {
		t.Fatal("충돌 commit을 버리지 않거나 사람 변경을 덮음")
	}
	if f.e.wiki == nil {
		f.tick()
	}
	second := wikiFinish(t, f)
	wikiPublishHeld(t, f, first.ID, false)
	if second.ID == first.ID || second.Status != "succeeded" || len(wikiRuns(t, f)) != 2 || string(wikiNotes(t, f, second.ID)["wiki_goals"]) != `["G-1"]` {
		t.Fatal("버린 commit의 Goal이 실패 소모 없이 새 run으로 돌아오지 않음", wikiRuns(t, f))
	}
}

func wikiPublishConflictLocked(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblewikiPublishConflictLocked)
}

// A publication waiting for the merge lock must not hide a later conflict from admission.
func bubblewikiPublishConflictLocked(t *testing.T) {

	f, first := newWikiPublish(t)
	human := wikiPublishEdit(wikiPublishPage(), "Human", 0)
	moved := f.commit(map[string]string{"docs/wiki/topic.md": human})
	f.moveMain(moved)
	// The publication job waits outside Tick for the merge lock.
	if !f.e.tryLockMerge(mergeLockOwner{Holder: "test"}) {
		t.Fatal("merge lock already held")
	}
	f.tick()
	if f.e.wiki == nil || f.publishedHead() != moved {
		t.Fatalf("잠금 중 게시 job이 없거나 게시됨: wiki=%t main=%s", f.e.wiki != nil, f.publishedHead())
	}
	f.e.unlockMerge()
	wikiFinish(t, f)
	if string(wikiNotes(t, f, first.ID)["wiki_dropped"]) != "true" || f.publishedHead() != moved {
		t.Fatal("충돌 commit을 버리지 않거나 사람 변경을 덮음")
	}
	// The dropped run no longer blocks admission, so its Goal must return in a new run.
	if f.e.wiki == nil {
		f.tick()
	}
	second := wikiFinish(t, f)
	if second.ID == first.ID || second.Status != "succeeded" || string(wikiNotes(t, f, second.ID)["wiki_goals"]) != `["G-1"]` {
		t.Fatal("버린 commit의 Goal이 기억된 판정에 막혀 새 run으로 돌아오지 않음", wikiRuns(t, f))
	}
}

func wikiPublishRestart(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiPublishRestart) }

func bubblewikiPublishRestart(t *testing.T) {

	f, _ := newWikiPublish(t)
	count, runs := f.provider.requestCount(), wikiRuns(t, f)
	f.e.deps.Git = publicationGit{Git: f.git, push: func(ctx context.Context, remote, commit, branch string) error {
		if err := f.git.PushCommit(ctx, remote, commit, branch); err != nil {
			return err
		}
		return errors.New("게시 뒤 결과 기록 전 중단")
	}}
	f.tick()
	wikiFinish(t, f)
	head := f.publishedHead()
	picks, pushes := len(f.calls("CherryPickWiki")), len(f.calls("PushCommit"))
	f.e = New(f.deps)
	f.tick()
	if wikiPublishMain(t, f) != head || len(f.calls("CherryPickWiki")) != picks || len(f.calls("PushCommit")) != pushes {
		t.Fatal("git에 완료된 위키를 재게시함")
	}
	wikiPublishUnchanged(t, f, count, runs)
}

func wikiPublishBackoff(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiPublishBackoff) }

func bubblewikiPublishBackoff(t *testing.T) {

	f, run := newWikiPublish(t)
	tries := 0
	f.e.deps.Git = publicationGit{Git: f.git, push: func(context.Context, string, string, string) error {
		tries++
		return errors.New("push unavailable")
	}}
	count, runs := f.provider.requestCount(), wikiRuns(t, f)
	f.tick()
	wikiFinish(t, f)
	history, releases := len(f.calls("WikiHistory")), len(f.calls("ReleaseWiki"))
	designOK(t, f.db.AppendEvent(f.ctx, run.ID, "note", "invalid wiki note", f.clock.Now()))
	f.tick()
	f.clock.advance(time.Minute - time.Nanosecond)
	f.tick()
	if tries != 1 || f.publishedHead() != f.base || len(f.calls("WikiHistory")) != history || len(f.calls("ReleaseWiki")) != releases {
		t.Fatal("실패를 1분 전에 재시도하거나 게시함", tries)
	}
	executionSQL(t, f, `DELETE FROM events WHERE payload='invalid wiki note'`)
	f.e.deps.Git = f.git
	f.clock.advance(time.Nanosecond)
	f.tick()
	wikiFinish(t, f)
	if len(f.calls("WikiHistory")) != history+2 {
		t.Fatal("retry 시각 뒤 게시 판정을 한 번씩 수행하지 않음")
	}
	wikiPublishMain(t, f)
	wikiPublishUnchanged(t, f, count, runs)
}

func wikiPublishLock(t *testing.T) { t.Parallel(); synctest.Test(t, bubblewikiPublishLock) }

func bubblewikiPublishLock(t *testing.T) {

	f, run := newWikiPublish(t)
	if !f.e.tryLockMerge(mergeLockOwner{Holder: "test"}) {
		t.Fatal("merge lock already held")
	}
	cancelCtx, cancel := context.WithCancel(f.ctx)
	canceled := make(chan error, 1)
	go func() { canceled <- f.e.publishWiki(cancelCtx, run.ID) }()
	synctest.Wait()
	cancel()
	if err := awaitSignal(t, f.waitCtx, canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("wiki lock wait did not unblock on cancel: %v", err)
	}
	f.tick()
	if f.e.wiki == nil || f.publishedHead() != f.base {
		t.Fatal("Task merge 잠금 중 위키 게시")
	}
	f.e.unlockMerge()
	wikiFinish(t, f)
	wikiPublishMain(t, f)
}

func wikiPublishHuman(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		name := map[bool]string{false: "disjoint", true: "same-line"}[conflict]
		t.Run(name, parallelFixtureBubble(func(t *testing.T) {

			wikiPublishHumanCase(t, conflict)
		}))
	}
}

func wikiPublishHumanCase(t *testing.T, conflict bool) {
	f, first := newWikiPublish(t)
	line := 15
	if conflict {
		line = 0
	}
	human := wikiPublishEdit(wikiPublishPage(), "Human", line)
	if err := os.Remove(filepath.Join(f.dir, "docs/wiki/topic.md")); err != nil {
		t.Fatal(err)
	}
	moved := f.commit(map[string]string{"docs/wiki/human/topic.md": human})
	f.moveMain(moved)
	f.tick()
	wikiFinish(t, f)
	if conflict {
		if string(wikiNotes(t, f, first.ID)["wiki_dropped"]) != "true" || f.publishedHead() != moved || f.fileAt(moved, "docs/wiki/human/topic.md") != human {
			t.Fatal("사람 rename/동일 줄 충돌을 덮음")
		}
		if f.e.wiki == nil {
			f.tick()
		}
		if second := wikiFinish(t, f); second.Status != "succeeded" {
			t.Fatal("충돌을 새 사서 run 실패로 소모함", second)
		}
		return
	}
	head := wikiPublishMain(t, f)
	if f.fileAt(head, "docs/wiki/human/topic.md") != wikiPublishEdit(human, "Librarian", 0) {
		t.Fatal("rename을 따른 겹치지 않는 편집에서 사람 줄 누락")
	}
	if _, err := f.git.FileAt(f.ctx, head, "docs/wiki/topic.md"); !errors.Is(err, gitops.ErrFileNotFound) {
		t.Fatal("사람이 옮긴 페이지가 원위치에 되살아남", err)
	}
}
