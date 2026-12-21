package main_test

import (
	"fmt"
	"os"
	"path/filepath"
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

func (a *fixtureAgent) codexPatches() {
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
}
