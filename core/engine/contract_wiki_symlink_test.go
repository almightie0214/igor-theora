package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func wikiCheckoutEngine(c *gitContract) (*Engine, *testProvider, *attemptState) {
	db, err := store.Open(filepath.Join(c.dir, ".theora", "data", "core.sqlite3"))
	c.must(err)
	c.t.Cleanup(func() { c.must(db.Close()) })
	c.must(db.AddGoal(c.ctx, graph.Goal{ID: "g1", Title: "Fixture", Spec: "Wiki checkout"},
		[]graph.Task{{GoalID: "g1", ID: "t1", Title: "Task", Spec: "Fixture", Status: graph.Pending, Touches: []string{"base.txt"}}}, nil))
	c.write(c.dir, ".theora/roles/librarian/agent.md", strings.Repeat("Document current repository knowledge and reasons. ", 180))
	provider := &testProvider{scripts: map[string]script{}, counts: map[string]int{}}
	e := New(Deps{Store: db, Git: c.git, Clock: newClock(), Provider: provider, ProjectPath: c.dir, Branch: "main", Limits: fixtureLimits(),
		Roles: Roles{Librarian: Role{Provider: "codex", Model: "librarian", ContextTokens: 166667}}})
	a := &attemptState{task: graph.Task{GoalID: store.WikiGoal, ID: store.WikiTask}, stage: "wiki", round: 1, base: c.base,
		worktree: filepath.Join(c.dir, ".theora", "worktrees", "wiki")}
	a.runID, err = db.StartWikiRun(c.ctx, store.Run{StartedAt: e.deps.Clock.Now(), BaseCommit: a.base, Worktree: a.worktree})
	c.must(err)
	c.must(e.writeNote(c.ctx, a.runID, map[string]any{"wiki_goals": []string{"g1"}}))
	return e, provider, a
}

func wikiSymlink(t *testing.T) {
	t.Parallel()
	template := contractTemplate(t)
	for _, action := range []string{"unchanged", "modify", "delete", "link"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			wikiSymlinkRun(newGitContract(t, true, template), action)
		})
	}
}

func wikiSymlinkRun(c *gitContract, action string) {
	const page = "docs/wiki/page.md"
	c.command("config", "core.symlinks", "false")
	c.write(c.dir, "docs/wiki/index.md", wikiIndex)
	c.write(c.dir, page, "target.md")
	oid := c.command("hash-object", "-w", page)
	c.command("add", ".")
	c.command("update-index", "--add", "--cacheinfo", "120000,"+oid+","+page)
	c.command("commit", "-qm", "Wiki symlink input")
	c.base = c.head(c.git)
	e, provider, a := wikiCheckoutEngine(c)
	provider.set("wiki/librarian", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			want := page
			if action == "link" {
				want = "broken wiki link"
			}
			requireText(c.t, lastTopicOutput(req), "tool_error", want)
			return codex.Response{}, errors.New("stop after validation rejection")
		}
		info, err := os.Lstat(filepath.Join(a.worktree, page))
		c.must(err)
		if !info.Mode().IsRegular() {
			c.t.Fatal("fixture did not checkout Git symlink as a regular file")
		}
		switch action {
		case "modify":
			return response(toolCall("write_file", map[string]any{"path": page, "content": "---\ndescription: Page\n---\nUpdated\n"}), toolCall("submit_wiki", map[string]any{"summary": "Update page"})), nil
		case "delete":
			return response(toolCall("delete_file", map[string]any{"path": page}), toolCall("submit_wiki", map[string]any{"summary": "Delete page"})), nil
		case "link":
			return wikiSubmitPage(wikiIndex + "[[page]]\n"), nil
		default:
			return wikiSubmitPage(wikiIndex + "Updated index.\n"), nil
		}
	})
	id := a.runID
	c.must(e.runWiki(c.ctx, a, e.agentSpec(c.ctx, a, "librarian"), []string{"g1"}, ""))
	run, err := e.deps.Store.LastRun(c.ctx, wikiRef(), "wiki")
	c.must(err)
	note, err := e.wikiNote(c.ctx, id)
	c.must(err)
	if action != "unchanged" {
		if run.Status != "failed" || note.Commit != "" || provider.count("wiki/librarian") != 2 {
			c.t.Fatalf("Git symlink %s accepted: %+v note=%+v", action, run, note)
		}
		return
	}
	if run.Status != "succeeded" || note.Commit == "" {
		c.t.Fatalf("untouched Git symlink blocked publication: %+v", run)
	}
	files, err := c.git.WikiAt(c.ctx, note.Commit)
	c.must(err)
	if files[page].Kind != "symlink" || string(files[page].Data) != "target.md" {
		c.t.Fatal("commit lost original Git symlink", files[page])
	}
}
