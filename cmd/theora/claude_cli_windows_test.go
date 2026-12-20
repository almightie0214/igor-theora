package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/windows"
)

// Hold a file without FILE_SHARE_DELETE to reproduce a cleanup failure.
func holdClaudeFile(t *testing.T, path string) func() {
	t.Helper()
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := windows.CloseHandle(h); err != nil {
			t.Error(err)
		}
	}
}

func TestClaudeCLICleanupFailures(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := claudeConsole(t, home, profile, "")
	c.call("POST", "/api/accounts", wire{"provider": claudeID}, 200)
	dir := claudeHome(profile, claudeID)
	if dacl := grantSecurity(t, dir); !strings.Contains(dacl, "D:P") || strings.Count(dacl, "(A;") != 2 || !strings.Contains(dacl, ";;;SY)") {
		t.Fatal(dacl)
	}
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "interrupt-now", "full", modelTarget(claudeID, "sonnet"))
	waitConsole(t, events, "child ready", func() bool { return strings.HasPrefix(c.view(path).Stream, "127.0.0.1:") })
	prompts, err := filepath.Glob(filepath.Join(dir, ".theora-turn-*", "instructions.txt"))
	if err != nil || len(prompts) != 1 {
		t.Fatal(prompts, err)
	}
	func() {
		defer holdClaudeFile(t, prompts[0])()
		c.call("POST", path+"/interrupt", nil, 200)
		waitConsole(t, events, "interrupted", func() bool { return c.view(path).Status == "idle" })
		for _, item := range c.view(path).Items {
			if item.Kind == "notice" && strings.Contains(item.Text, "정리 실패") && strings.Contains(item.Text, prompts[0]) {
				return
			}
		}
		t.Error("cleanup failure missing from conversation")
	}()
	func() {
		defer holdClaudeFile(t, filepath.Join(dir, "fixture-login"))()
		response := string(c.call("DELETE", "/api/accounts/"+claudeID, nil, 500))
		if !strings.Contains(response, "fixture-login") || !strings.Contains(response, "cli-accounts") {
			t.Fatal(response)
		}
	}()
	c.call("DELETE", "/api/accounts/"+claudeID, nil, 200)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("account retained", err)
	}
}
