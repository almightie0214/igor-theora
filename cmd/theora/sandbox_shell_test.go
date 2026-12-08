package main_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 50: auto mode runs an unjudged shell command within srt limits and asks about that command if sandbox startup fails.
func TestSRTSandboxConversationShell(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	outside := filepath.Join(testdir.New(t), "outside.txt")
	command, script := "sh sample.sh", "sample.sh"
	source := fmt.Sprintf("echo Inside\necho outside > %q\n", outside)
	if runtime.GOOS == "windows" {
		command, script = "cmd /c sample.cmd", "sample.cmd"
		source = fmt.Sprintf("@echo off\r\necho Inside\r\necho outside > \"%s\"\r\n", outside)
	}
	actions := map[string]func(codex.Request) codex.Item{
		"Simple command": sandboxCall("shell", "command", "echo available"),
		"Run sample":     sandboxCall("shell", "command", command),
		"Retry sample":   sandboxCall("shell", "command", command),
	}
	c := sandboxConsole(t, actions)
	defer c.sandboxRestartForCleanup()
	testdir.Write(t, filepath.Join(c.repo, script), source)
	c.call("PUT", "/api/conversations/mode", map[string]string{"mode": "auto"}, 200)
	c.sandboxOpen()
	parent := filepath.Join(c.home, "sandbox")
	testdir.Write(t, parent, "occupied")
	c.sendMessage(c.path, "Run sample")
	p := c.sandboxPending()
	if p.Target != command || !strings.Contains(p.Reason, "샌드박스") {
		t.Fatalf("permission card: %s (%s)", p.Target, p.Reason)
	}
	c.sandboxAnswer(p, "deny")
	c.sandboxReply("Run sample")
	c.sendMessage(c.path, "Simple command")
	if got := c.sandboxReply("Simple command"); !strings.Contains(got, "available") {
		t.Fatalf("independent command: %s", got)
	}
	if err := os.Remove(parent); err != nil {
		t.Fatal(err)
	}
	c.sendMessage(c.path, "Retry sample")
	got := c.sandboxReply("Retry sample")
	if !strings.Contains(got, "Inside") || strings.Contains(got, "exit_code=0") || !strings.Contains(got, "샌드박스") {
		t.Fatalf("restricted command: %s", got)
	}
	if _, err := os.Stat(outside); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("file outside project after restricted write: %v", err)
	}
}

func (c *sandboxChat) sandboxRestartForCleanup() {
	c.t.Helper()
	c.stop()
	// Restart before t.Context is canceled. The new console's cleanup stops it before SRT checks grants.
	startConsole(c.t, c.home, c.profile, "")
}
