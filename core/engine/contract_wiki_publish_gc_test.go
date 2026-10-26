package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
)

func wikiPublishGC(t *testing.T) {
	t.Parallel()
	template := contractTemplate(t)
	for _, mode := range []string{"direct", "BEHIND", "DIRTY"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			wikiPublishGCRun(newGitContract(t, true, template), mode)
		})
	}
}

func wikiPublishGCRun(c *gitContract, mode string) {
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
	var host *wikiPublishHost
	first := ""
	if mode != "direct" {
		host = &wikiPublishHost{pullHost: &pullHost{git: c.git, repo: "github.com/test/repo", pulls: map[string][]gitops.Pull{}}}
		e.deps.Pulls = host
		wikiGCMoveMain(c, "Before PR\n")
		_, err := e.publishWiki(c.ctx)
		c.must(err)
		first = host.pulls["main:"+wikiPublishBranch(run)][0].HeadRefOid
		included, err := c.git.IsAncestor(c.ctx, note.Commit, first)
		c.must(err)
		if included {
			c.t.Fatal("PR fixture must not keep the original commit through ancestry")
		}
		host.pulls["main:"+wikiPublishBranch(run)][0].MergeStateStatus = mode
		wikiGCMoveMain(c, "After PR\n")
		_, err = c.git.Local(c.ctx, filepath.Join(c.dir, ".theora", "worktrees", "integration"), "checkout", "--detach", c.base)
		c.must(err)
	}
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
	_, err = e.publishWiki(c.ctx)
	c.must(err)
	if host != nil {
		prs, _, _, err := host.PullsForBranch(c.ctx, "main", wikiPublishBranch(run))
		c.must(err)
		next := prs[0].HeadRefOid
		if next == first || c.at(next, "outside.txt") != "After PR\n" {
			c.t.Fatal("PR did not refresh from the original after GC")
		}
		c.moveRemote("main", next)
	}
	_, err = e.publishWiki(c.ctx)
	c.must(err)
	head, pending, err := e.wikiPublication(c.ctx)
	c.must(err)
	goals, _, err := c.git.WikiHistory(c.ctx, head)
	c.must(err)
	if pending != nil || !goals["g1"] || c.at(head, "docs/wiki/index.md") != wikiIndex+"Published knowledge.\n" || provider.count("wiki/librarian") != 1 {
		c.t.Fatal("GC publication did not complete with the same model result", pending, goals)
	}
	if refs := c.command("for-each-ref", "--format=%(refname)", fmt.Sprintf("refs/theora-wiki/%d", run.ID)); refs != "" {
		c.t.Fatal("completed publication retained pending ref", refs)
	}
}

func wikiGCMoveMain(c *gitContract, body string) {
	c.write(c.dir, "outside.txt", body)
	c.command("add", "outside.txt")
	c.command("commit", "-qm", "Main moved")
	c.moveRemote("main", c.head(c.git))
}
