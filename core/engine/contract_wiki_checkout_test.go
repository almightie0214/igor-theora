package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Git owns conversion and index modes; engine consumes checkout bytes and kinds.
type wikiCheckoutGit struct {
	Git
	crlf, link bool
}

func (g wikiCheckoutGit) AddWorktree(ctx context.Context, path, branch, base string) error {
	if err := g.Git.AddWorktree(ctx, path, branch, base); err != nil {
		return err
	}
	if !g.crlf {
		return nil
	}
	files, err := g.Git.WikiWorktree(ctx, path)
	if err != nil {
		return err
	}
	for name, file := range files {
		data := strings.ReplaceAll(string(file.Data), "\n", "\r\n")
		if err := os.WriteFile(filepath.Join(path, filepath.FromSlash(name)), []byte(data), 0600); err != nil {
			return err
		}
	}
	return nil
}

func (g wikiCheckoutGit) WikiWorktree(ctx context.Context, path string) (map[string]gitops.WikiFile, error) {
	files, err := g.Git.WikiWorktree(ctx, path)
	if file, ok := files["docs/wiki/page.md"]; ok && g.link {
		file.Kind = "symlink"
		files["docs/wiki/page.md"] = file
	}
	return files, err
}

func wikiCheckoutAttempt(f *fixture) *attemptState {
	f.write(".theora/roles/librarian/agent.md", strings.Repeat("Document current repository knowledge and reasons. ", 180))
	f.deps.Roles.Librarian = Role{Provider: "codex", Model: "librarian", ContextTokens: 166667}
	f.e = New(f.deps)
	a := &attemptState{task: graph.Task{GoalID: store.WikiGoal, ID: store.WikiTask}, stage: "wiki", round: 1, base: f.base, worktree: f.e.wikiTree()}
	var err error
	a.runID, err = f.db.StartWikiRun(f.ctx, store.Run{StartedAt: f.clock.Now(), BaseCommit: a.base, Worktree: a.worktree})
	designOK(f.t, err)
	designOK(f.t, f.e.writeNote(f.ctx, a.runID, map[string]any{"wiki_goals": []string{"G-1"}}))
	return a
}

func wikiCheckout(t *testing.T) {
	t.Parallel()
	for _, changed := range []string{"", "docs/wiki/human/note.md", "docs/wiki/.gitignore"} {
		t.Run(changed, parallelFixtureBubble(func(t *testing.T) {

			wikiCheckoutRun(t, changed)
		}))
	}
}

func wikiCheckoutRun(t *testing.T, changed string) {
	f := newFixture(t, oneTask(), nil)
	files := map[string]string{"docs/wiki/index.md": wikiIndex, "docs/wiki/human/note.md": "Human notes\n", "docs/wiki/.gitignore": ".obsidian/\n"}
	f.base = f.commit(files)
	f.deps.Git = wikiCheckoutGit{Git: f.git, crlf: true}
	a := wikiCheckoutAttempt(f)
	f.provider.set("wiki/librarian", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n != 0 {
			requireText(t, lastTopicOutput(req), "tool_error", changed)
			return codex.Response{}, errors.New("stop after validation rejection")
		}
		if changed != "" {
			// Submit must validate even an edit that did not use a file tool.
			f.write(filepath.Join(".theora", "worktrees", "wiki", changed), strings.ReplaceAll(files[changed], "\n", "\r\n")+"Changed\r\n")
		}
		return wikiSubmitPage(wikiIndex + "Updated index.\n"), nil
	})
	id := a.runID
	designOK(t, f.e.runWiki(f.ctx, a, f.e.agentSpec(f.ctx, a, "librarian"), []string{"G-1"}, ""))
	run, err := f.db.LastRun(f.ctx, wikiRef(), "wiki")
	designOK(t, err)
	note, err := f.e.wikiNote(f.ctx, id)
	designOK(t, err)
	if changed == "" {
		if run.Status != "succeeded" || note.Commit == "" || f.provider.count("wiki/librarian") != 1 {
			t.Fatalf("untouched checkout rejected: %+v note=%+v", run, note)
		}
		for _, name := range []string{"docs/wiki/human/note.md", "docs/wiki/.gitignore"} {
			if f.fileAt(note.Commit, name) != strings.ReplaceAll(files[name], "\n", "\r\n") {
				t.Error("engine changed untouched checkout bytes", name)
			}
		}
	} else if run.Status != "failed" || note.Commit != "" || f.provider.count("wiki/librarian") != 2 {
		t.Fatalf("forbidden edit accepted: %s %+v note=%+v", changed, run, note)
	}
}
