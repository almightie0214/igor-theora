package engine

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func wikiCheckout(t *testing.T) {
	t.Parallel()
	template := contractTemplate(t)
	for _, mode := range []string{"attributes", "autocrlf"} {
		for _, changed := range []string{"", "docs/wiki/human/note.md", "docs/wiki/.gitignore"} {
			t.Run(mode+"/"+changed, func(t *testing.T) {
				t.Parallel()
				wikiCheckoutRun(t, template, mode, changed)
			})
		}
	}
}

func wikiCheckoutRun(t *testing.T, template, mode, changed string) {
	c := newGitContract(t, true, template)
	c.command("config", "core.autocrlf", "false")
	if mode == "attributes" {
		c.write(c.dir, ".gitattributes", "docs/wiki/** text eol=crlf\n")
	}
	c.write(c.dir, "docs/wiki/index.md", wikiIndex)
	c.write(c.dir, "docs/wiki/human/note.md", "Human notes\n")
	c.write(c.dir, "docs/wiki/.gitignore", ".obsidian/\n")
	c.command("add", ".")
	c.command("commit", "-qm", "Wiki checkout input")
	c.base = c.head(c.git)
	if mode == "autocrlf" {
		c.command("config", "core.autocrlf", "true")
	}
	db, err := store.Open(filepath.Join(c.dir, ".theora", "data", "core.sqlite3"))
	c.must(err)
	t.Cleanup(func() { c.must(db.Close()) })
	c.must(db.AddGoal(c.ctx, graph.Goal{ID: "g1", Title: "Fixture", Spec: "Wiki checkout"},
		[]graph.Task{{GoalID: "g1", ID: "t1", Title: "Task", Spec: "Fixture", Status: graph.Pending, Touches: []string{"base.txt"}}}, nil))
	c.write(c.dir, ".theora/roles/librarian/agent.md", strings.Repeat("Document current repository knowledge and reasons. ", 180))
	provider := &testProvider{scripts: map[string]script{}, counts: map[string]int{}}
	e := New(Deps{Store: db, Git: c.git, Clock: newClock(), Provider: provider, ProjectPath: c.dir, Limits: fixtureLimits(),
		Roles: Roles{Librarian: Role{Provider: "codex", Model: "librarian", ContextTokens: 166667}}})
	a := &attemptState{task: graph.Task{GoalID: store.WikiGoal, ID: store.WikiTask}, stage: "wiki", round: 1, base: c.base,
		worktree: filepath.Join(c.dir, ".theora", "worktrees", "wiki")}
	a.runID, err = db.StartWikiRun(c.ctx, store.Run{StartedAt: e.deps.Clock.Now(), BaseCommit: a.base, Worktree: a.worktree})
	if err != nil {
		t.Fatal(err)
	}
	id := a.runID
	provider.set("wiki/librarian", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n != 0 {
			requireText(t, lastTopicOutput(req), "tool_error", changed)
			return codex.Response{}, errors.New("stop after validation rejection")
		}
		for _, name := range []string{"docs/wiki/human/note.md", "docs/wiki/.gitignore"} {
			if !strings.Contains(c.disk(a.worktree, name), "\r\n") || strings.Contains(c.at(c.base, name), "\r") {
				t.Error("fixture did not checkout LF blobs as CRLF", name)
			}
		}
		if changed != "" {
			// Exercise submit validation independently of the file-tool permission check.
			c.write(a.worktree, changed, c.disk(a.worktree, changed)+"Changed\r\n")
		}
		return wikiSubmitPage(wikiIndex + "Updated index.\n"), nil
	})
	spec := e.agentSpec(c.ctx, a, "librarian")
	if err := e.runWiki(c.ctx, a, spec, []string{"g1"}, ""); err != nil {
		t.Fatal(err)
	}
	run, err := db.LastRun(c.ctx, wikiRef(), "wiki")
	if err != nil {
		t.Fatal(err)
	}
	note, err := e.wikiNote(c.ctx, id)
	c.must(err)
	if changed == "" {
		if run.Status != "succeeded" || note.Commit == "" || provider.count("wiki/librarian") != 1 {
			t.Fatalf("untouched CRLF checkout rejected: %+v note=%+v", run, note)
		}
		for _, name := range []string{"docs/wiki/human/note.md", "docs/wiki/.gitignore"} {
			if c.at(note.Commit, name) != c.at(c.base, name) {
				t.Error("wiki commit changed untouched protected file", name)
			}
		}
	} else if run.Status != "failed" || note.Commit != "" || provider.count("wiki/librarian") != 2 {
		t.Fatalf("forbidden edit accepted: %s %+v note=%+v", changed, run, note)
	}
}
