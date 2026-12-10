package main_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior F13: automatic modes run sandboxed shell commands, and default uses the read-only verdict.
func TestSRTSandboxConversationShell(t *testing.T) {
	testdir.SRT(t)
	command := "printf '(%s)' \"$EXAMPLE\""
	if runtime.GOOS == "windows" {
		command = "echo (%EXAMPLE%)"
	}
	c := actionConsole(t, sandboxModel(map[string]func(codex.Request) codex.Item{
		"Run first":  sandboxCall("shell", "command", command, "env", map[string]string{"EXAMPLE": "first"}),
		"Run second": sandboxCall("shell", "command", command, "env", map[string]string{"EXAMPLE": "second"}),
		"Read":       sandboxCall("shell", "command", "echo read-only"),
		"Write":      sandboxCall("shell", "command", "echo changed > note.txt"),
	}), func(q codex.Request) codex.Response {
		state := actionState(t, q)
		if state.Project != "" {
			checkScoreSchema(t, q, "asked", "critical", "export", "loss", "system")
			return riskScores(0.1, 0.1, 0.1)
		}
		checkScoreSchema(t, q, "read_only")
		if len(state.Conversation) != 0 || state.Dir == "" {
			t.Errorf("read-only state: %+v", state)
		}
		score := 0.45
		if state.Command == "echo read-only" {
			score = 0.95
		}
		return scoreReply("read_only", score)
	})
	c.sandboxOpen()
	for i, mode := range []string{"auto", "edit"} {
		c.call("PUT", c.path+"/mode", map[string]string{"mode": mode}, 200)
		word := []string{"first", "second"}[i]
		c.sendMessage(c.path, "Run "+word)
		if out := c.sandboxReply("Run " + word); !strings.Contains(out, "("+word+")") || !strings.Contains(out, "exit_code=0") {
			t.Fatal(out)
		}
	}
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "default"}, 200)
	c.sendMessage(c.path, "Read")
	if out := c.sandboxReply("Read"); !strings.Contains(out, "read-only") || !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	c.sendMessage(c.path, "Write")
	p := c.sandboxPending()
	if p.Host || !strings.Contains(p.Reason, "읽기 전용으로 판정되지 않음") {
		t.Fatal(p)
	}
	c.sandboxAnswer(p, "deny")
	c.sandboxReply("Write")
	c.sandboxNote("")

	boxes := filepath.Join(c.home, "sandbox")
	if entries, err := os.ReadDir(boxes); err != nil || len(entries) != 1 {
		t.Fatalf("expected an open sandbox: %v %v", entries, err)
	}
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
	c.sendMessage(c.path, "Run first")
	c.sandboxWait("full shell finished and sandbox closed", func(v conversation.View) bool {
		entries, err := os.ReadDir(boxes)
		return v.Status == "idle" && err == nil && len(entries) == 0
	})
}

// Behavior F12: edit mode asks once for host execution, memory edits and outside writes.
func TestSRTHostAndOutsideWrite(t *testing.T) {
	testdir.SRT(t)
	marker := filepath.Join(testdir.New(t), "outside.txt")
	actions := map[string]func(codex.Request) codex.Item{}
	c := sandboxConsole(t, actions)
	memo := filepath.Join(c.home, "memory", "user.md")
	testdir.Write(t, memo, "before")
	actions["Host command"] = sandboxCall("shell", "command", "echo host > outside.txt", "host", true, "dir", filepath.Dir(marker), "env", map[string]string{"EXAMPLE": "ok"})
	actions["Write outside"] = sandboxCall("write", "path", marker, "content", "outside")
	actions["Edit memory"] = sandboxCall("edit", "path", memo, "old", "before", "new", "after")
	c.mode = "edit"
	c.sandboxOpen()
	for _, word := range []string{"Host command", "Write outside", "Edit memory"} {
		c.sendMessage(c.path, word)
		p := c.sandboxPending()
		if word == "Host command" && (!p.Host || p.Env["EXAMPLE"] != "ok" || p.Dir != filepath.Dir(marker) || !strings.Contains(p.Reason, "샌드박스 밖")) {
			t.Fatal(p)
		}
		target := map[string]string{"effect": "allow", "action": p.Action, "target": p.Target}
		c.call("POST", c.path+"/asks/"+p.ID, map[string]any{"decision": "rule", "rule": target}, 400)
		c.sandboxAnswer(p, "deny")
		c.sandboxReply(word)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("outside write: %v", err)
	}
	if data, err := os.ReadFile(memo); err != nil || string(data) != "before" {
		t.Errorf("memory = %s, %v", data, err)
	}
	c.sendMessage(c.path, "Write outside")
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	c.sandboxWait("authorized outside write", func(v conversation.View) bool {
		data, _ := os.ReadFile(marker)
		return v.Status == "idle" && string(data) == "outside"
	})
}

func (c *sandboxChat) sandboxRestartForCleanup() {
	c.t.Helper()
	c.stop()
	// Restart before t.Context is canceled. The new console's cleanup stops it before SRT checks grants.
	startConsole(c.t, c.home, c.profile, "")
}
