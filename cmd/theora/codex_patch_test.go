package main_test

import (
	"fmt"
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

// Behavior: the person has back what an agent changed by itself, all the files of one change, also where the backup of the turn
// does not hold them: in a folder without Git, and in one that Git ignores.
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

func (a *fixtureAgent) codexTwoFiles() {
	var changes []wire
	for _, name := range []string{"one", "two"} {
		changes = append(changes, wire{"path": "out/" + name + ".txt", "kind": wire{"type": "update", "move_path": nil}, "diff": "@@ -1 +1 @@\n-" + name + "\n+changed\n"})
	}
	item := wire{"id": "patch-1", "type": "fileChange", "changes": changes, "status": "inProgress"}
	a.codexNotify("item/started", wire{"item": item})
	a.codexApproval("fileChange", "patch-1", "accept", wire{})
	for _, name := range []string{"one", "two"} {
		mustFixture(os.WriteFile(filepath.Join("out", name+".txt"), []byte("changed"), 0600))
	}
	item["status"] = "completed"
	a.codexNotify("item/completed", wire{"item": item})
}

func (a *fixtureAgent) codexPatches(prompt string) string {
	if strings.Contains(prompt, "two files") {
		a.codexTwoFiles()
		return "changed both"
	}
	dir, err := os.Getwd()
	mustFixture(err)
	path := filepath.Join(dir, "run.py")
	check := func(num int, root any, want string, changes ...wire) {
		id := fmt.Sprintf("call_%d", num)
		item := wire{"type": "fileChange", "id": id, "changes": changes, "status": "inProgress"}
		a.codexNotify("item/started", wire{"item": item})
		fmt.Println(fixtureJSON(wire{"method": "item/fileChange/requestApproval", "id": num, "params": wire{"itemId": id, "threadId": a.scenario, "turnId": "turn-1", "grantRoot": root, "reason": nil, "startedAtMs": 1797817666043}}))
		reply := a.codexRead()
		insist(reply["id"] == float64(num) && reply["result"].(wire)["decision"] == want, reply)
		item["status"] = "declined"
		if want == "accept" {
			item["status"] = "completed"
		}
		a.codexNotify("item/completed", wire{"item": item})
	}
	add := func(p string) wire { return wire{"path": p, "kind": wire{"type": "add"}, "diff": "print(123)\n"} }
	check(0, nil, "accept", add(path))
	check(1, dir, "accept", add(path))
	check(2, nil, "accept", add(path), add("second.py"))
	check(3, nil, "decline", add(path), add("../outside"))
	check(4, dir, "decline", add(path), add(".git/config"))
	check(5, nil, "decline", add(path), wire{"path": "second.py", "kind": wire{"type": "update", "move_path": "third.py"}})
	check(6, nil, "decline")
	check(8, nil, "decline", add(path), add("blocked.txt"))
	if os.Symlink(filepath.Dir(dir), "link") == nil {
		check(7, nil, "decline", add(path), add("link/out"))
	}
	return "patch verified"
}
