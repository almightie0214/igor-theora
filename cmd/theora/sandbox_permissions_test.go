package main_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func sandboxWrites(words ...string) map[string]func(codex.Request) codex.Item {
	actions := map[string]func(codex.Request) codex.Item{}
	for _, word := range words {
		actions[word] = sandboxCall("write", "path", "note.txt", "content", word)
	}
	return actions
}

func (c *sandboxChat) sandboxNote(want string) {
	c.t.Helper()
	data, err := os.ReadFile(filepath.Join(c.repo, "note.txt"))
	if want == "" && errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil || string(data) != want {
		c.t.Fatalf("note.txt = %q, %v; want %q", data, err, want)
	}
}

// Behavior 47: edited rules govern the next matching request and a stale deletion is refused.
func TestSRTSandboxEditRules(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	otherRepo := projectRepo(t)
	c := sandboxConsole(t, sandboxWrites("Try writing", "Write again"))
	c.mode = "edit"
	c.sandboxOpen()
	first := permission.Rule{Project: c.repo, Action: "write", Target: "draft.txt", Effect: "deny"}
	second := permission.Rule{Project: c.repo, Action: "write", Target: "note.txt", Effect: "deny"}
	for _, rule := range []permission.Rule{first, second} {
		c.call("POST", "/api/permissions", rule, 200)
	}
	var list struct{ Rules []permission.Rule }
	c.get("/api/permissions", &list)
	index := slices.Index(list.Rules, first)
	if index < 0 {
		t.Fatal("draft rule missing from permissions")
	}
	slot := fmt.Sprintf("/api/permissions/%d", index)
	c.call("DELETE", slot, first, 200)
	c.call("DELETE", slot, first, 400)
	c.sendMessage(c.path, "Try writing")
	if got := c.sandboxReply("Try writing"); !strings.Contains(got, "거부") {
		t.Fatalf("write result: %s", got)
	}
	c.sandboxNote("")
	other := *c
	other.repo = otherRepo
	other.sandboxOpen()
	other.sendMessage(other.path, "Try writing")
	if out := other.sandboxReply("Try writing"); strings.HasPrefix(out, "error:") {
		t.Fatal(out)
	}
	other.sandboxNote("Try writing")

	c.call("DELETE", slot, second, 200)
	c.sendMessage(c.path, "Write again")
	c.sandboxReply("Write again")
	c.sandboxNote("Write again")
}

// Behavior 48: changing a live conversation's mode affects its next tool request.
func TestSRTSandboxLiveMode(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := sandboxConsole(t, sandboxWrites("First edit", "Next edit"))
	c.sandboxOpen()
	path := c.path + "/mode"
	c.call("PUT", path, map[string]string{"mode": "edit"}, 200)
	c.sendMessage(c.path, "First edit")
	c.sandboxReply("First edit")
	c.sandboxNote("First edit")
	c.call("PUT", path, map[string]string{"mode": "default"}, 200)
	c.sendMessage(c.path, "Next edit")
	c.sandboxAnswer(c.sandboxPending(), "deny")
	c.sandboxReply("Next edit")
	c.sandboxNote("First edit")
}

// Behavior 49: permission answers control file writes and an intervening deny rule still blocks an approved write.
func TestSRTSandboxPermissionAnswer(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := sandboxConsole(t, sandboxWrites("Allowed edit", "Refused edit", "Restricted edit"))
	c.sandboxOpen()
	for _, tc := range []struct{ word, decision string }{
		{"Allowed edit", "allow_once"}, {"Refused edit", "deny"}, {"Restricted edit", "allow_once"},
	} {
		c.sendMessage(c.path, tc.word)
		p := c.sandboxPending()
		if tc.word == "Restricted edit" {
			c.call("POST", "/api/permissions", permission.Rule{Project: c.repo, Action: "write", Target: "note.txt", Effect: "deny"}, 200)
		}
		c.sandboxAnswer(p, tc.decision)
		c.sandboxReply(tc.word)
		c.sandboxNote("Allowed edit")
	}
}
