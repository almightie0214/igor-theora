package main_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior F10: restoring a sandbox turn recovers local files, Git history and the original branch.
func TestSRTConversationRestoreTurn(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	outside := filepath.Join(testdir.New(t), "outside")
	c := sandboxConsole(t, map[string]func(codex.Request) codex.Item{"Change checkout": sandboxCall("shell", "command", "node change.cjs")})
	defer c.sandboxRestartForCleanup()
	initial, err := testdir.Git(c.repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testdir.Git(c.repo, "branch", "saved"); err != nil {
		t.Fatal(err)
	}
	testdir.Write(t, filepath.Join(c.repo, "src", "note"), "uncommitted contents")
	testdir.Write(t, filepath.Join(c.repo, "change.cjs"), fmt.Sprintf(`const fs = require('node:fs');
const cp = require('node:child_process');
cp.execFileSync('git',['branch','-D','saved']);
fs.rmSync('src',{recursive:true});
try { fs.rmSync('.git',{recursive:true,force:true}) } catch(e) { console.log('git: '+e.code) }
try {fs.writeFileSync(%s,'changed')} catch(e) { console.log('outside: '+e.code) }
`, strconv.Quote(outside)))
	c.call("PUT", "/api/conversations/mode", map[string]string{"mode": "auto"}, 200)
	c.sandboxOpen()
	c.sendMessage(c.path, "Change checkout")
	reply := c.sandboxReply("Change checkout")
	if !strings.Contains(reply, "outside: EACCES") && !strings.Contains(reply, "outside: EPERM") && !strings.Contains(reply, "outside: EROFS") {
		t.Fatalf("outside write reason: %s", reply)
	}
	if _, err := os.Stat(outside); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside file: %v", err)
	}
	seq := restorableWord(t, c, "Change checkout")
	c.call("POST", fmt.Sprintf("%s/turns/%d/restore", c.path, seq), nil, 200)
	data, err := os.ReadFile(filepath.Join(c.repo, "src", "note"))
	if err != nil || string(data) != "uncommitted contents" {
		t.Fatalf("restored files: %s %v", data, err)
	}
	for _, ref := range []string{"HEAD", "refs/heads/saved"} {
		if got, err := testdir.Git(c.repo, "rev-parse", ref); err != nil || got != initial {
			t.Fatalf("restored %s: %s %v", ref, got, err)
		}
	}
	// A locked config can survive a recursive delete. Also exercise complete
	// metadata loss after the sandbox has stopped, without weakening that lock.
	if err := os.Rename(filepath.Join(c.repo, ".git"), filepath.Join(testdir.New(t), "old-git")); err != nil {
		t.Fatal(err)
	}
	c.call("POST", fmt.Sprintf("%s/turns/%d/restore", c.path, seq), nil, 200)
	if got, err := testdir.Git(c.repo, "rev-parse", "saved"); err != nil || got != initial {
		t.Fatalf("lost Git directory: %s %v", got, err)
	}

}

func restorableWord(t *testing.T, c *sandboxChat, text string) int {
	t.Helper()
	for _, item := range c.view(c.path).Items {
		if item.Restorable && item.Kind == "human" && item.Text == text {
			return item.Seq
		}
	}
	t.Fatalf("missing restore action on %q", text)
	return 0
}

// Behavior F11: archiving and reopening preserve turn backups; deleting the archive removes them.
func TestSRTConversationDeleteTurnBackups(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := sandboxConsole(t, map[string]func(codex.Request) codex.Item{"Change note": sandboxCall("write", "path", "note", "content", "after")})
	c.call("PUT", "/api/conversations/mode", map[string]string{"mode": "auto"}, 200)
	testdir.Write(t, filepath.Join(c.repo, "note"), "before")
	c.sandboxOpen()
	c.sendMessage(c.path, "Change note")
	c.sandboxReply("Change note")
	seq := restorableWord(t, c, "Change note")
	c.stop()
	console := startConsole(t, c.home, c.profile, "")
	id := filepath.Base(c.path)
	backup := oneArchivePath(t, c.home, "projects", "*", "conversations", id, "turns.git")
	console.call("POST", c.path+"/archive", nil, 200)
	pack := oneArchivePath(t, c.home, "archive", "*", id+".tar.gz")
	console.call("POST", fmt.Sprintf("%s/turns/%d/restore", c.path, seq), nil, 200)
	data, err := os.ReadFile(filepath.Join(c.repo, "note"))
	if err != nil || string(data) != "before" {
		t.Fatalf("archived turn restored %q: %v", data, err)
	}
	console.call("POST", c.path+"/archive", nil, 200)
	console.call("POST", "/api/archives/delete", map[string][]string{"ids": {id}}, 200)
	for _, path := range []string{backup, pack} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("deleted backup %s: %v", path, err)
		}
	}
	console.call("GET", c.path, nil, 404)
}
