package engine

import (
	"context"
	"testing"
	"testing/synctest"
)

func wikiPublishPendingReset(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblewikiPublishPendingReset)
}

func bubblewikiPublishPendingReset(t *testing.T) {
	f, run := newWikiPublish(t)
	count, runs := f.provider.requestCount(), wikiRuns(t, f)
	note, err := f.e.wikiNote(f.ctx, run.ID)
	designOK(t, err)
	moved := f.commit(map[string]string{"outside.txt": "Main advanced\n"})
	f.moveMain(moved)
	close(f.e.switchPending)
	history, fetches := len(f.calls("WikiHistory")), len(f.calls("Fetch"))
	f.tick()
	if f.e.wiki != nil || len(f.calls("WikiHistory")) != history || len(f.calls("Fetch")) != fetches {
		t.Fatal("교체 대기 중 게시 판정 또는 게시 job 시작")
	}
	f.e = New(f.deps)
	designOK(t, f.e.resetWiki(f.ctx))
	wikiPublishHeld(t, f, run.ID, true)
	f.tick()
	wikiFinish(t, f)
	head := wikiPublishMain(t, f)
	if f.fileAt(head, "docs/wiki/topic.md") != f.fileAt(note.Commit, "docs/wiki/topic.md") || f.fileAt(head, "outside.txt") != "Main advanced\n" {
		t.Fatal("reset publication lost model result or moved main")
	}
	if parents := f.parents(head); len(parents) != 1 || parents[0] != moved {
		t.Fatal("reset publication did not use new main", parents)
	}
	f.tick()
	wikiPublishHeld(t, f, run.ID, false)
	wikiPublishUnchanged(t, f, count, runs)
}

func wikiPublishWorkerLifetime(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f, run := newWikiPublish(t)
		entered := make(chan struct{})
		cancelled := make(chan struct{})
		f.e.deps.Git = publicationGit{Git: f.git, push: func(ctx context.Context, _, _, _ string) error {
			requireNoDeadline(t, f.clock, ctx, "wiki push")
			close(entered)
			<-ctx.Done()
			close(cancelled)
			return ctx.Err()
		}}
		// Tick must return even though the publication cannot finish before Leave.
		f.tick()
		awaitSignal(t, f.waitCtx, entered)
		history, releases := len(f.calls("WikiHistory")), len(f.calls("ReleaseWiki"))
		// A read of this run's Events would fail; PendingWiki ignores invalid JSON.
		designOK(t, f.db.AppendEvent(f.ctx, run.ID, "note", "invalid wiki note", f.clock.Now()))
		for range 3 {
			f.tick()
		}
		if len(f.calls("WikiHistory")) != history || len(f.calls("ReleaseWiki")) != releases {
			t.Fatal("게시 job 동안 판정 반복")
		}
		f.e.LockSwitch()
		safe, err := f.e.CanSwitch(f.ctx)
		f.e.UnlockSwitch()
		if err != nil || safe {
			t.Fatal("교체 판정이 게시 job을 무시함", safe, err)
		}
		designOK(t, f.e.Leave(f.waitCtx))
		awaitSignal(t, f.waitCtx, cancelled)
		wikiPublishHeld(t, f, run.ID, true)
	})
}

func wikiPublishWithoutAdmission(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"role-off", "no-request", "cannot-start"} {
		t.Run(name, parallelFixtureBubble(func(t *testing.T) {
			f, _ := newWikiPublish(t)
			count, runs := f.provider.requestCount(), wikiRuns(t, f)
			switch name {
			case "role-off":
				f.deps.Roles.Librarian = Role{}
			case "no-request":
				executionSQL(t, f, `DELETE FROM events WHERE json_extract(payload,'$.wiki_request') IS NOT NULL`)
			case "cannot-start":
				f.deps.Roles.Implementer = Role{}
			}
			f.e = New(f.deps)
			f.tick()
			wikiFinish(t, f)
			wikiPublishMain(t, f)
			f.tick()
			wikiPublishUnchanged(t, f, count, runs)
		}))
	}
}
