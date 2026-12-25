package main_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// What a conversation did in its worktree comes into the project's folder beside what the person has there. Nothing that they
// wrote is lost, also of a line that came before, and nothing changes at all where both changed the same.
func TestConsolePull(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	repo := filepath.Join(testdir.New(t), "shop")
	// lines gives a file with some of its lines changed.
	lines := func(changed map[int]string) string {
		all := strings.Split(strings.Repeat("same ", 20), " ")
		for i, line := range changed {
			all[i] = line
		}
		return strings.Join(all, "\n")
	}
	if err := testdir.Seed(repo, map[string]string{"price.txt": lines(nil), "stock.txt": "one\n", ".gitignore": ".env\n"}); err != nil {
		t.Fatal(err)
	}
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) { return testdir.Text("Ready."), nil })
	c := startConsole(t, home, profile, model)
	c.waitCleanup()
	c.listChatModels("openai")
	events := c.events(t.Context(), "")
	var made struct{ ID string }
	if err := json.Unmarshal(c.call("POST", "/api/conversations", map[string]any{"model": modelTarget("openai", "chat"), "project": repo, "text": "Look", "apart": map[string]any{}}, 200), &made); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + made.ID
	c.waitReply(events, path, "Ready.")
	folder := c.view(path).Folder
	state := func() string {
		return mustGit(t, repo, "rev-parse", "HEAD") + mustGit(t, repo, "status", "--porcelain")
	}
	price := func(want string) {
		t.Helper()
		if got, err := os.ReadFile(filepath.Join(repo, "price.txt")); err != nil || string(got) != want {
			t.Errorf("price: %v\n%s\nwant\n%s", err, got, want)
		}
	}
	pull := func(want int) {
		t.Helper()
		var plan conversation.PullView
		c.get(path+"/pull", &plan)
		c.call("POST", path+"/pull", map[string]any{"sum": plan.Sum}, want)
	}

	testdir.Write(t, filepath.Join(folder, "stock.txt"), "two\n")
	mustGit(t, folder, "commit", "-am", "stock")
	testdir.Write(t, filepath.Join(folder, "price.txt"), lines(map[int]string{2: "theirs"}))
	testdir.Write(t, filepath.Join(folder, ".env"), "KEY=theirs\n")
	testdir.Write(t, filepath.Join(repo, "price.txt"), lines(map[int]string{18: "mine"}))
	mustGit(t, repo, "add", "price.txt")
	testdir.Write(t, filepath.Join(repo, "note.txt"), "mine\n")
	testdir.Write(t, filepath.Join(repo, ".env"), "KEY=mine\n")
	before := state()
	pull(200)
	price(lines(map[int]string{2: "theirs", 18: "mine"}))
	c.call("POST", path+"/pull/undo", map[string]any{}, 200)
	price(lines(map[int]string{18: "mine"}))
	if after := state(); after != before {
		t.Errorf("taken back: %s\nwant %s", after, before)
	}

	pull(200)
	testdir.Write(t, filepath.Join(folder, "price.txt"), lines(map[int]string{2: "theirs again"}))
	testdir.Write(t, filepath.Join(repo, "price.txt"), lines(map[int]string{2: "theirs", 10: "mine too", 18: "mine"}))
	pull(200)
	price(lines(map[int]string{2: "theirs again", 10: "mine too", 18: "mine"}))

	// Git's list of the files still has the size and the second of the file before this edit.
	mustGit(t, folder, "add", "price.txt")
	edited, index := filepath.Join(folder, "price.txt"), mustGit(t, folder, "rev-parse", "--path-format=absolute", "--git-path", "index")
	info, err := os.Stat(edited)
	if err != nil {
		t.Fatal(err)
	}
	testdir.Write(t, edited, lines(map[int]string{2: "theirs anew."}))
	for _, name := range []string{edited, index} {
		if err := os.Chtimes(name, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
	}
	pull(200)
	price(lines(map[int]string{2: "theirs anew.", 10: "mine too", 18: "mine"}))
	mustGit(t, folder, "add", "--force", ".env")
	pull(400)
	mustGit(t, folder, "reset", "--quiet", "--", ".env")

	testdir.Write(t, filepath.Join(folder, "price.txt"), lines(map[int]string{2: "theirs at last"}))
	testdir.Write(t, filepath.Join(repo, "price.txt"), lines(map[int]string{2: "mine now", 18: "mine"}))
	before = state()
	pull(409)
	price(lines(map[int]string{2: "mine now", 18: "mine"}))
	if after := state(); after != before {
		t.Errorf("after both changed the same: %s\nwant %s", after, before)
	}
	for name, want := range map[string]string{"note.txt": "mine\n", ".env": "KEY=mine\n", "stock.txt": "two\n"} {
		if got, err := os.ReadFile(filepath.Join(repo, name)); err != nil || string(got) != want {
			t.Errorf("%s: %v %q", name, err, got)
		}
	}
	receiveKeeps(t, c, repo)
	plantedFolder(t, c, path, folder)
}

// receiveKeeps has a person take what origin has into the project's folder. Of what only they have there, nothing is written
// over: neither what Git ignores nor what is not committed.
func receiveKeeps(t *testing.T, c *testConsole, repo string) {
	t.Helper()
	base := testdir.New(t)
	remote, other := filepath.Join(base, "remote.git"), filepath.Join(base, "other")
	mustGit(t, repo, "init", "--bare", "--quiet", remote)
	mustGit(t, repo, "remote", "add", "origin", remote)
	mustGit(t, repo, "push", "--quiet", "origin", "main")
	mustGit(t, repo, "clone", "--quiet", "--branch", "main", remote, other)
	mine := map[string]string{".env": "KEY=mine\n", "note.txt": "mine\n"}
	place := func(repo string) string {
		var git conversation.ProjectGit
		c.get("/api/projects/git?repo="+url.QueryEscape(repo), &git)
		return git.Origin
	}
	receive := func(theirs, want string) (end conversation.Received) {
		t.Helper()
		mustGit(t, other, "reset", "--quiet", "--hard", "HEAD~1")
		testdir.Write(t, filepath.Join(other, theirs), "from another computer\n")
		mustGit(t, other, "add", "--force", theirs)
		mustGit(t, other, "commit", "--quiet", "-m", theirs)
		mustGit(t, other, "push", "--quiet", "--force", "origin", "main")
		if err := json.Unmarshal(c.call("POST", "/api/projects/receive", conversation.ReceiveWish{Repo: repo, Place: place(repo), Branch: "main"}, 200), &end); err != nil {
			t.Fatal(err)
		}
		if end.Refused == nil && want != "" || end.Refused != nil && end.Refused.Said != want {
			t.Errorf("receiving %s: %+v", theirs, end)
		}
		for name, want := range mine {
			if got, err := os.ReadFile(filepath.Join(repo, name)); err != nil || string(got) != want {
				t.Errorf("%s: %v %q", name, err, got)
			}
		}
		return end
	}
	mustGit(t, other, "commit", "--quiet", "--allow-empty", "-m", "nothing")
	receive(".env", ".env")
	receive("note.txt", "note.txt")
	if end := receive("shelf.txt", ""); end.Count != 1 {
		t.Errorf("nothing came: %+v", end)
	}
	// Nor does it come from another place than the screen said.
	seen, was := place(repo), mustGit(t, repo, "rev-parse", "HEAD")
	mustGit(t, other, "commit", "--quiet", "--allow-empty", "-m", "of somebody else")
	mustGit(t, repo, "remote", "set-url", "origin", other)
	c.call("POST", "/api/projects/receive", conversation.ReceiveWish{Repo: repo, Place: seen, Branch: "main"}, 409)
	if now := mustGit(t, repo, "rev-parse", "HEAD"); now != was {
		t.Errorf("received %s from elsewhere", now)
	}
	mustGit(t, repo, "remote", "set-url", "origin", remote)
}

// plantedFolder has a person look at a folder, and press on it, in which the model made repositories that name a program, a
// server and another computer. None of these is started or asked.
func plantedFolder(t *testing.T, c *testConsole, path, folder string) {
	t.Helper()
	sub, apart, outside := filepath.Join(folder, "sub"), filepath.Join(folder, "apart"), testdir.New(t)
	ran, server := filepath.Join(outside, "ran"), filepath.Join(outside, "server")
	run := func(steps ...[]string) (out string) {
		t.Helper()
		for _, step := range steps {
			out = mustGit(t, step[0], step[1:]...)
		}
		return out
	}
	testdir.Write(t, filepath.Join(sub, "a.txt"), "one\n")
	testdir.Write(t, filepath.Join(sub, ".gitattributes"), "*.txt filter=planted\n")
	run([]string{sub, "init", "--quiet"}, []string{sub, "add", "."}, []string{sub, "commit", "--quiet", "-m", "one"}, []string{folder, "add", "-A"}, []string{folder, "commit", "--quiet", "-m", "sub"})
	branch, next := run([]string{folder, "branch", "--show-current"}), run([]string{folder, "commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "from another computer"})
	run([]string{folder, "push", "--quiet", "origin", next + ":refs/heads/" + branch}, []string{sub, "config", "filter.planted.clean", "echo ran > '" + filepath.ToSlash(ran) + "'; cat"})
	testdir.Write(t, filepath.Join(sub, "a.txt"), "two\n")
	testdir.WriteJSON(t, filepath.Join(c.home, "data", "sandbox-folders.json"), map[string][]string{fileio.NormalizedPath(folder): {}})
	c.call("GET", path+"/pull", nil, 200)
	var list struct{ Next conversation.NextCommit }
	c.get(path+"/diff?range=work", &list)
	c.call("POST", path+"/commit", map[string]any{"message": "nothing", "sum": list.Next.Sum}, 200) // It says why there is none.
	var end conversation.Received
	if err := json.Unmarshal(c.call("POST", "/api/projects/receive", conversation.ReceiveWish{Repo: folder, Place: mustGit(t, folder, "remote", "get-url", "origin"), Branch: branch}, 200), &end); err != nil || end.Refused == nil {
		t.Errorf("a merge that looks into the submodule: %+v %v", end, err)
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Errorf("a program that the model planted ran outside the sandbox: %v", err)
	}

	testdir.Write(t, filepath.Join(apart, "a.txt"), "one\n")
	tree := run([]string{apart, "init", "--quiet"}, []string{apart, "add", "."}, []string{apart, "commit", "--quiet", "-m", "one"}, []string{apart, "rm", "--quiet", "--cached", "a.txt"},
		[]string{apart, "update-ref", "refs/remotes/origin/main", "HEAD"}, []string{apart, "config", "core.repositoryFormatVersion", "1"},
		[]string{apart, "config", "extensions.partialClone", "origin"}, []string{apart, "config", "remote.origin.url", server}, []string{outside, "clone", "--quiet", "--bare", apart, server},
		[]string{server, "config", "uploadpack.allowFilter", "true"}, []string{server, "config", "uploadpack.allowAnySHA1InWant", "true"}, []string{apart, "rev-parse", "HEAD^{tree}"})
	if err := os.Remove(filepath.Join(apart, ".git", "objects", tree[:2], tree[2:])); err != nil { // Git would ask the server for it.
		t.Fatal(err)
	}
	c.call("GET", "/api/space/worktrees", nil, 200)
	c.call("POST", path+"/clear-worktree", nil, 400)
	if came, err := filepath.Glob(filepath.Join(apart, ".git", "objects", "pack", "*")); err != nil || len(came) > 0 {
		t.Errorf("a server that the model named was asked: %v %v", err, came)
	}
	if runtime.GOOS == "windows" { // Only there does a path lead to another computer.
		testdir.Write(t, filepath.Join(folder, "away", ".git"), "gitdir: //192.0.2.1/share/away\n")
		c.call("GET", path+"/diff?range=work", nil, 400)
	}
}
