package main_test

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A model pushes only what the person let go: the branch that the card named, over nothing that origin has, and with no hook
// that a model could have written.
func TestModelPush(t *testing.T) {
	t.Parallel()
	c := sandboxConsole(t)
	origin, ran := filepath.Join(testdir.New(t), "origin.git"), filepath.Join(testdir.New(t), "ran")
	mustGit(t, c.repo, "init", "-q", "--bare", origin)
	mustGit(t, c.repo, "remote", "add", "origin", origin)
	mustGit(t, c.repo, "config", "core.hooksPath", "hooks")
	hook := filepath.Join(c.repo, "hooks", "pre-push")
	testdir.Write(t, hook, "#!/bin/sh\necho ran > '"+filepath.ToSlash(ran)+"'\n")
	if err := os.Chmod(hook, 0755); err != nil {
		t.Fatal(err)
	}
	main := mustGit(t, c.repo, "branch", "--show-current")
	commit := func(title string) string {
		mustGit(t, c.repo, "commit", "-q", "--allow-empty", "-m", title)
		return mustGit(t, c.repo, "rev-parse", "HEAD")
	}
	has := func(branch, want string) {
		t.Helper()
		if got, _ := testdir.Git(origin, "for-each-ref", "--format=%(objectname)", "refs/heads/"+branch); strings.TrimSpace(got) != want {
			t.Fatalf("origin has %s of %s, want %q", got, branch, want)
		}
	}
	push := func(word string) { c.sandboxSend(word, testdir.CallReply("git_push")) }

	first := commit("First")
	c.sandboxOpen()
	push("Push it")
	p := c.sandboxPending()
	if p.Keep != "conversation" || !strings.Contains(p.Summary, origin) || !strings.Contains(p.Summary, main) || !strings.Contains(p.Summary, " First") {
		t.Fatalf("card: %+v", p)
	}
	has(main, "")
	c.answerFor(p, "rule", "git_push", 400)
	c.answerFor(p, "conversation", "", 200)
	c.sandboxResult("Push it")
	has(main, first)
	push("Push more")
	c.sandboxResult("Push more")
	second := commit("Second")
	push("Push the second")
	c.sandboxResult("Push the second")
	has(main, second)

	// What was allowed is that branch, a yes is to what the card showed, and a new branch is not another's of the same name.
	mustGit(t, c.repo, "switch", "-q", "-c", "other")
	commit("Elsewhere")
	refused := func(word string, meanwhile func(), want string) {
		t.Helper()
		push(word)
		p := c.sandboxPending()
		meanwhile()
		c.sandboxAnswer(p, "allow_once")
		if out := c.sandboxResult(word); !strings.HasPrefix(out, "error:") {
			t.Error(out)
		}
		has("other", want)
	}
	refused("Push what is shown", func() { commit("Slipped in") }, "")
	elsewhere := filepath.Join(testdir.New(t), "elsewhere.git")
	mustGit(t, c.repo, "init", "-q", "--bare", elsewhere)
	refused("Push there", func() { mustGit(t, c.repo, "remote", "set-url", "origin", elsewhere) }, "")
	mustGit(t, c.repo, "remote", "set-url", "origin", origin)
	refused("Push the other", func() { mustGit(t, origin, "update-ref", "refs/heads/other", first) }, first)

	mustGit(t, c.repo, "switch", "-q", "-c", "planned")
	commit("Planned")
	c.call("PUT", c.path+"/mode", map[string]bool{"planning": true}, 200)
	push("Push the plan")
	if out := c.sandboxResult("Push the plan"); !strings.HasPrefix(out, "error:") {
		t.Error(out)
	}
	has("planned", "")
	if _, err := os.Stat(ran); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a hook of the folder ran: %v", err)
	}

	// What a person presses goes where the screen said too.
	var shown struct{ Push conversation.Outgoing }
	c.get("/api/projects/push?repo="+url.QueryEscape(c.repo), &shown)
	wish := conversation.PushWish{Repo: c.repo, Place: shown.Push.Place, Branch: shown.Push.Branch, Commit: shown.Push.Commit}
	mustGit(t, c.repo, "remote", "set-url", "origin", elsewhere)
	c.call("POST", "/api/projects/push", wish, 409)
	if got := mustGit(t, elsewhere, "for-each-ref"); got != "" {
		t.Errorf("a push went where nobody let it: %s", got)
	}
	mustGit(t, c.repo, "remote", "set-url", "origin", origin)
	c.call("POST", "/api/projects/push", wish, 200)
	has("planned", wish.Commit)
}
