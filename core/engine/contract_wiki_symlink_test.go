package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func wikiSymlink(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"unchanged", "modify", "delete", "link"} {
		t.Run(action, parallelFixtureBubble(func(t *testing.T) {

			wikiSymlinkRun(t, action)
		}))
	}
}

func wikiSymlinkRun(t *testing.T, action string) {
	const page = "docs/wiki/page.md"
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"docs/wiki/index.md": wikiIndex, page: "target.md"})
	f.deps.Git = wikiCheckoutGit{Git: f.git, link: true}
	a := wikiCheckoutAttempt(f)
	f.provider.set("wiki/librarian", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			want := page
			if action == "link" {
				want = "broken wiki link"
			}
			requireText(t, lastTopicOutput(req), "tool_error", want)
			return codex.Response{}, errors.New("stop after validation rejection")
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
	designOK(t, f.e.runWiki(f.ctx, a, f.e.agentSpec(f.ctx, a, "librarian"), []string{"G-1"}, ""))
	run, err := f.db.LastRun(f.ctx, wikiRef(), "wiki")
	designOK(t, err)
	note, err := f.e.wikiNote(f.ctx, id)
	designOK(t, err)
	if action != "unchanged" {
		if run.Status != "failed" || note.Commit != "" || f.provider.count("wiki/librarian") != 2 {
			t.Fatalf("symlink %s accepted: %+v note=%+v", action, run, note)
		}
		return
	}
	if run.Status != "succeeded" || note.Commit == "" || f.fileAt(note.Commit, page) != "target.md" {
		t.Fatalf("untouched symlink blocked or changed: %+v", run)
	}
}
