package main_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func (c *sandboxChat) sandboxWrite(word string) {
	c.t.Helper()
	c.sandboxSend(word, testdir.CallReply("write", "path", "note.txt", "content", word))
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
func TestSandboxEditRules(t *testing.T) {
	t.Parallel()
	otherRepo := projectRepo(t)
	c := sandboxConsole(t)
	c.mode = "auto"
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
	c.sandboxWrite("Try writing")
	if got := c.sandboxResult("Try writing"); !strings.Contains(got, "거부") {
		t.Fatalf("write result: %s", got)
	}
	c.sandboxNote("")
	other := *c
	other.repo = otherRepo
	other.sandboxOpen()
	other.sandboxWrite("Try writing")
	if out := other.sandboxResult("Try writing"); strings.HasPrefix(out, "error:") {
		t.Fatal(out)
	}
	other.sandboxNote("Try writing")

	c.call("DELETE", slot, second, 200)
	c.sandboxWrite("Write again")
	c.sandboxResult("Write again")
	c.sandboxNote("Write again")
}

// Behavior 48: changing a live conversation's mode affects its next tool request.
func TestSandboxLiveMode(t *testing.T) {
	t.Parallel()
	c := sandboxConsole(t)
	c.sandboxOpen()
	path := c.path + "/mode"
	c.call("PUT", path, map[string]string{"mode": "auto"}, 200)
	c.sandboxWrite("First edit")
	c.sandboxResult("First edit")
	c.sandboxNote("First edit")
	c.call("PUT", path, map[string]string{"mode": "default"}, 200)
	c.sandboxWrite("Next edit")
	c.sandboxAnswer(c.sandboxPending(), "deny")
	c.sandboxResult("Next edit")
	c.sandboxNote("First edit")
}

// Behavior 49: permission answers control file writes and an intervening deny rule still blocks an approved write. A
// person who keeps the records of other projects to themselves is asked before one is read.
func TestSandboxPermissionAnswer(t *testing.T) {
	t.Parallel()
	c := sandboxConsole(t)
	repo := c.repo
	c.repo = projectRepo(t)
	c.sandboxOpen()
	c.repo = repo
	c.sandboxOpen()
	c.call("POST", "/api/permissions", permission.Rule{Action: "read", Target: filepath.Join(c.home, "projects") + "/**", Effect: "ask"}, 200)
	c.sandboxSend("Look elsewhere", testdir.CallReply("past", "query", "Hello", "other_projects", true))
	c.sandboxAnswer(c.sandboxPending(), "deny")
	if out := c.sandboxResult("Look elsewhere"); strings.Contains(out, "theora://c/") {
		t.Fatalf("read without leave: %s", out)
	}
	for _, tc := range []struct{ word, decision string }{
		{"Allowed edit", "allow_once"}, {"Refused edit", "deny"}, {"Restricted edit", "allow_once"},
	} {
		c.sandboxWrite(tc.word)
		p := c.sandboxPending()
		if tc.word == "Restricted edit" {
			c.call("POST", "/api/permissions", permission.Rule{Project: c.repo, Action: "write", Target: "note.txt", Effect: "deny"}, 200)
		}
		c.sandboxAnswer(p, tc.decision)
		c.sandboxResult(tc.word)
		c.sandboxNote("Allowed edit")
	}
}
