package engine

import (
	"context"
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func wikiPublishGC(t *testing.T) {
	t.Parallel()
	wikiPublishGCRun(newGitContract(t, true, contractTemplate(t)))
}

func wikiPublishGCRun(c *gitContract) {
	c.write(c.dir, "docs/wiki/index.md", wikiIndex)
	c.command("add", ".")
	c.command("commit", "-qm", "Wiki publication input")
	c.base = c.head(c.git)
	c.moveRemote("main", c.base)
	e, provider, a := wikiCheckoutEngine(c)
	provider.set("wiki/librarian", func(context.Context, codex.Request, int) (codex.Response, error) {
		return wikiSubmitPage(wikiIndex + "Published knowledge.\n"), nil
	})
	c.must(e.runWiki(c.ctx, a, e.agentSpec(c.ctx, a, "librarian"), []string{"g1"}, ""))
	run, err := e.deps.Store.LastRun(c.ctx, wikiRef(), "wiki")
	c.must(err)
	note, err := e.wikiNote(c.ctx, run.ID)
	c.must(err)
	if run.Status != "succeeded" || note.Commit == "" {
		c.t.Fatalf("wiki run did not create publication: %+v %+v", run, note)
	}
	c.write(c.dir, "outside.txt", "Main advanced\n")
	c.command("add", "outside.txt")
	c.command("commit", "-qm", "Main moved")
	moved := c.head(c.git)
	c.moveRemote("main", moved)
	// Reset and GC must not depend on a worktree HEAD or an unexpired reflog.
	e = New(e.deps)
	c.must(e.resetWiki(c.ctx))
	c.command("reflog", "expire", "--expire=now", "--all")
	c.command("gc", "--prune=now")
	exists, err := c.git.CommitExists(c.ctx, note.Commit)
	c.must(err)
	if !exists {
		c.t.Fatal("pending original wiki commit was collected")
	}
	finished, err := e.publishWiki(c.ctx)
	c.must(err)
	if !finished {
		c.t.Fatal("direct wiki publication did not finish")
	}
	head, pending, err := e.wikiPublication(c.ctx)
	c.must(err)
	goals, _, err := c.git.WikiHistory(c.ctx, head)
	c.must(err)
	if pending != nil || !goals["g1"] || c.at(head, "docs/wiki/index.md") != wikiIndex+"Published knowledge.\n" || provider.count("wiki/librarian") != 1 {
		c.t.Fatal("GC publication did not complete with the same model result", pending, goals)
	}
	if parents := c.parents(head); len(parents) != 1 || parents[0] != moved || c.at(head, "outside.txt") != "Main advanced\n" {
		c.t.Fatal("GC publication did not cherry-pick onto the new main", parents)
	}
	if refs := c.command("for-each-ref", "--format=%(refname)", fmt.Sprintf("refs/theora-wiki/%d", run.ID)); refs != "" {
		c.t.Fatal("completed publication retained pending ref", refs)
	}
}
