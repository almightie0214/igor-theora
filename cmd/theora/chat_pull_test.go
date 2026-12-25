package main_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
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
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := testdir.Git(dir, args...)
		if err != nil {
			t.Fatal(args, err, out)
		}
		return out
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
	state := func() string { return git(repo, "rev-parse", "HEAD") + git(repo, "status", "--porcelain") }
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
	git(folder, "commit", "-am", "stock")
	testdir.Write(t, filepath.Join(folder, "price.txt"), lines(map[int]string{2: "theirs"}))
	testdir.Write(t, filepath.Join(folder, ".env"), "KEY=theirs\n")
	testdir.Write(t, filepath.Join(repo, "price.txt"), lines(map[int]string{18: "mine"}))
	git(repo, "add", "price.txt")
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
	git(folder, "add", "price.txt")
	edited, index := filepath.Join(folder, "price.txt"), strings.TrimSpace(git(folder, "rev-parse", "--path-format=absolute", "--git-path", "index"))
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
	git(folder, "add", "--force", ".env")
	pull(400)
	git(folder, "reset", "--quiet", "--", ".env")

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
	plantedPull(t, folder, func() { c.call("GET", path+"/pull", nil, 200) })
}

// plantedPull looks at what a pull would bring from a folder in which the model made a submodule that names a program.
func plantedPull(t *testing.T, folder string, look func()) {
	t.Helper()
	sub, ran := filepath.Join(folder, "sub"), filepath.Join(testdir.New(t), "ran")
	testdir.Write(t, filepath.Join(sub, "a.txt"), "one\n")
	testdir.Write(t, filepath.Join(sub, ".gitattributes"), "*.txt filter=planted\n")
	for _, step := range [][]string{{sub, "init", "--quiet"}, {sub, "add", "."}, {sub, "commit", "--quiet", "-m", "one"}, {folder, "add", "sub"}, {folder, "commit", "--quiet", "-m", "sub"},
		{sub, "config", "filter.planted.clean", "echo ran > '" + filepath.ToSlash(ran) + "'; cat"}} {
		if out, err := testdir.Git(step[0], step[1:]...); err != nil {
			t.Fatal(step, err, out)
		}
	}
	testdir.Write(t, filepath.Join(sub, "a.txt"), "two\n")
	look()
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Errorf("a program that the model planted ran outside the sandbox: %v", err)
	}
}
