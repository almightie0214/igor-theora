package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestCodexCLIProjectPatch(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	repo := projectRepo(t)
	c := codexProjectConsole(t, home, profile, repo)
	c.call("POST", "/api/accounts", wire{"provider": codexID}, 200)
	c.call("POST", "/api/permissions", wire{"project": repo, "action": "write", "target": "blocked.txt", "effect": "deny"}, 200)
	events := c.events(t.Context(), "")
	path := c.createWithModel(repo, "auto-patch", "auto", asCodex("astra"))
	c.waitReply(events, path, "patch verified")
}

// Undo also covers changes through dynamic tools outside the turn's Git backup.
func TestCodexCLIChangesGoBack(t *testing.T) {
	t.Parallel()
	for name, git := range map[string]bool{"without Git": false, "ignored by Git": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home, profile := testdir.Home(t)
			repo := projectRepo(t)
			if git {
				testdir.Write(t, filepath.Join(repo, ".gitignore"), "out/\n")
			} else if err := os.RemoveAll(filepath.Join(repo, ".git")); err != nil {
				t.Fatal(err)
			}
			one, two := filepath.Join(repo, "out", "one.txt"), filepath.Join(repo, "out", "two.txt")
			testdir.Write(t, one, "one")
			testdir.Write(t, two, "two")
			c := codexProjectConsole(t, home, profile, repo)
			c.call("POST", "/api/accounts", wire{"provider": codexID}, 200)
			events := c.events(t.Context(), "")
			path := c.createWithModel(repo, "auto-patch two files", "auto", asCodex("astra"))
			c.waitReply(events, path, "changed both")
			checkOutside(t, "the change", map[string]string{one: "changed", two: "changed"})
			c.goBack(path, changedTurn(t, c.view(path), "auto-patch two files"), "files", 200)
			checkOutside(t, "taken back", map[string]string{one: "one", two: "two"})
		})
	}
}

func (a *fixtureAgent) codexPatches(prompt string) string {
	if strings.Contains(prompt, "two files") {
		for _, name := range []string{"one", "two"} {
			a.codexHost("write", wire{"path": "out/" + name + ".txt", "content": "changed"})
		}
		return "changed both"
	}
	a.codexApproval("fileChange", "native", "decline", wire{"grantRoot": "."})
	a.codexHost("write", wire{"path": "blocked.txt", "content": "forbidden"})
	if _, err := os.Stat("blocked.txt"); !os.IsNotExist(err) {
		panic("write despite deny rule")
	}
	a.codexHost("write", wire{"path": "run.py", "content": "print(123)\n"})
	data, err := os.ReadFile("run.py")
	mustFixture(err)
	insist(string(data) == "print(123)\n", string(data))
	return "patch verified"
}
