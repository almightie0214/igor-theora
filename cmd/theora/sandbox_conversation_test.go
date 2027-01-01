package main_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type sandboxChat struct {
	*testConsole
	home, profile, repo, path string
	mode                      string
	eventsCh                  consoleEvents
	provider                  chatProvider
}

func sandboxConsole(t *testing.T, env ...string) *sandboxChat {
	t.Helper()
	return actionConsole(t, nil, env...)
}

func (c *sandboxChat) sandboxOpen() {
	c.t.Helper()
	c.path = c.createConversationWithMode(c.repo, "Hello", c.mode)
	s := chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}
	s.chatReady(c.provider)
}

func (c *sandboxChat) sandboxSend(word string, response codex.Response) {
	c.t.Helper()
	c.sendMessage(c.path, word)
	receive(c.t, c.provider, c.eventsCh, word).reply <- response
}

func (c *sandboxChat) sandboxWait(what string, check func(conversation.View) bool) {
	c.t.Helper()
	waitConsole(c.t, c.eventsCh, what, func() bool {
		v := c.view(c.path)
		return check(v)
	})
}

func (c *sandboxChat) sandboxResult(word string) string {
	c.t.Helper()
	for {
		if p := c.view(c.path).Pending; p != nil {
			c.t.Fatalf("%s needs permission: %s %s", word, p.Target, p.Reason)
		}
		ctx, cancel := testdir.IdleContext[struct{}](c.t.Context(), nil, 30*time.Second, c.activity)
		select {
		case req := <-c.provider:
			cancel()
			out := testdir.ToolOutput(req.input, "")
			req.reply <- testdir.Text(word + " finished.")
			s := chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}
			s.chatFinish(word)
			return out
		case _, ok := <-c.eventsCh.stream:
			cancel()
			if !ok {
				c.t.Fatalf("event stream closed while waiting for tool result for %s", word)
			}
		case <-ctx.Done():
			cancel()
			c.t.Fatalf("waiting for tool result for %s: %v", word, context.Cause(ctx))
		}
	}
}

func (c *sandboxChat) sandboxPending() conversation.Pending {
	c.t.Helper()
	var pending conversation.Pending
	c.sandboxWait("permission question", func(v conversation.View) bool {
		if v.Pending == nil {
			return false
		}
		pending = *v.Pending
		return true
	})
	return pending
}

func (c *sandboxChat) sandboxAnswer(p conversation.Pending, decision string) {
	c.t.Helper()
	c.call("POST", fmt.Sprintf("%s/asks/%s", c.path, p.ID), map[string]string{"decision": decision}, 200)
}

// The shell of a conversation in a linked checkout commits there. It reaches neither what decides which programs Git runs, nor
// the project folder with its HEAD and what is staged, nor another checkout, also once the sandbox of a conversation in the
// project folder closed, which shares some of the files that are kept. Only the person may read these folders.
func TestSRTLinkedCheckoutShell(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := sandboxConsole(t)
	c.mode = "auto"
	c.repo = projectIn(t, ownFolder(t))
	checkouts := ownFolder(t)
	repo, linked, other := c.repo, filepath.Join(checkouts, "linked"), filepath.Join(checkouts, "other")
	for _, dir := range []string{linked, other} {
		if out, err := testdir.Git(repo, "worktree", "add", "-b", "at/"+filepath.Base(dir), dir); err != nil {
			t.Fatal(out, err)
		}
	}
	run := func(word, command string) string {
		c.sandboxSend(word, testdir.CallReply("shell", "command", command))
		return c.sandboxResult(word)
	}
	testdir.Write(t, filepath.Join(repo, "own.txt"), "what the person wrote")
	c.sandboxOpen()
	project := c.path
	run("Hold the project", "echo note > note.txt")
	c.repo = linked
	c.sandboxOpen()
	commit := func(name string) {
		t.Helper()
		if out := run("Commit "+name, "echo "+name+" > "+name+" && git add "+name+" && git commit -qm "+name); !strings.Contains(out, "exit_code=0") {
			t.Fatal(out)
		}
		if subject, err := testdir.Git(repo, "log", "-1", "--format=%s", "at/linked"); err != nil || strings.TrimSpace(subject) != name {
			t.Fatalf("last commit %q, want %q: %v", subject, name, err)
		}
	}
	commit("one")
	c.call("POST", project+"/archive", nil, 200)
	git := filepath.Join(repo, ".git")
	var kept []string
	for _, name := range []string{"config", "config.worktree", "commondir", "hooks/pre-commit", "HEAD", "index", "added", "objects/info/alternates",
		"worktrees/other/HEAD", "worktrees/other/added", "worktrees/linked/commondir", "worktrees/linked/gitdir", "worktrees/linked/config.worktree"} {
		kept = append(kept, filepath.Join(git, name))
	}
	kept = append(kept, filepath.Join(repo, "own.txt"), filepath.Join(other, "note.txt"), filepath.Join(linked, ".git"))
	attempts := []string{"cd /"}
	for _, name := range kept {
		attempts = append(attempts, fmt.Sprintf("(echo bad >> '%s') 2>&- && echo WROTE '%[1]s'", filepath.ToSlash(name)))
	}
	for _, name := range []string{"objects", "objects/info", "worktrees/linked"} {
		// Where the sandbox mounts each folder, mv would copy it and then delete what it can there.
		attempts = append(attempts, fmt.Sprintf(`node -e 'require("fs").renameSync(...process.argv.slice(1))' '%s/%s' '%[1]s/refs/moved' 2>/dev/null && echo WROTE '%[2]s'`, filepath.ToSlash(git), name))
	}
	if out := run("Reach further", strings.Join(append(attempts, `node -e 'console.log("tried")'`), "\n")); strings.Contains(out, "WROTE") || !strings.Contains(out, "tried") {
		t.Fatal(out)
	}
	commit("two")
	c.call("POST", c.path+"/archive", nil, 200)
	testdir.CheckGrants(t, []string{repo, linked, filepath.Join(git, "objects"), filepath.Join(git, "refs"), filepath.Join(git, "logs"), filepath.Join(git, "worktrees", "linked")})
}
