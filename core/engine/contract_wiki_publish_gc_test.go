package engine

import "testing"
import "testing/synctest"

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
	f.e = New(f.deps)
	designOK(t, f.e.resetWiki(f.ctx))
	wikiPublishHeld(t, f, run.ID, true)
	_, pending, err := f.e.wikiPublication(f.ctx)
	designOK(t, err)
	if pending == nil || pending.ID != run.ID {
		t.Fatal("reset lost pending publication", pending)
	}
	finished, err := f.e.publishWiki(f.ctx)
	designOK(t, err)
	if !finished {
		t.Fatal("pending publication did not finish")
	}
	head := wikiPublishMain(t, f)
	if f.fileAt(head, "docs/wiki/topic.md") != f.fileAt(note.Commit, "docs/wiki/topic.md") || f.fileAt(head, "outside.txt") != "Main advanced\n" {
		t.Fatal("reset publication lost model result or moved main")
	}
	if parents := f.parents(head); len(parents) != 1 || parents[0] != moved {
		t.Fatal("reset publication did not use new main", parents)
	}
	_, pending, err = f.e.wikiPublication(f.ctx)
	designOK(t, err)
	if pending != nil {
		t.Fatal("completed publication remains pending", pending)
	}
	wikiPublishHeld(t, f, run.ID, false)
	wikiPublishUnchanged(t, f, count, runs)
}
