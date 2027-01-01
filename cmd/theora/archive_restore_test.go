package main_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Opening a packed item restores its conversation, session records and Git history.
// A damaged item stays archived while other items remain accessible.
func TestConsoleOpenArchive(t *testing.T) {
	t.Parallel()
	t.Run("resume after reopening", checkArchivedResume)
	t.Run("worktree", checkWorktreeBack)
	t.Run("before it is compressed", checkUncompressed)
	j := deepHomeJob(t)
	j.finish()
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) { return testdir.Text("Edition ready."), nil })
	c := startConsole(t, j.home, j.profile, model)
	path, attached := archiveChat(t, c, j.repo)
	task := "/api/tasks/" + j.id
	session := j.session(c, "implementer") + "/transcript"
	patch := task + "/diff?file=edition.txt"
	before := c.call("GET", session, nil, 200)
	originalPatch := c.call("GET", patch, nil, 200)
	read := func() (kept [][]byte) {
		for _, link := range attached {
			kept = append(kept, c.call("GET", link, nil, 200))
		}
		return kept
	}
	// So are the words that the person went back over.
	events := c.events(t.Context(), "")
	c.sendMessage(path, "Read it again")
	(&chatSession{testConsole: c, events: events, path: path}).chatFinish("Read it again")
	back := c.goBack(path, startedTurn(t, c.view(path), "Read it again"), "both", 200)
	attached = append(attached, fmt.Sprintf("%s/rewound/%d", path, back.Rewind))
	// Words not sent yet, in the box and aside, are kept too.
	proof := c.attach(path, codex.File{Name: "proof.txt", Data: []byte("Second proof\n")})
	unsent := c.call("PUT", path+"/drafts", map[string]any{"input": map[string]string{"text": "Is the"}, "stash": map[string]any{"text": "Compare it with this proof", "files": proof}}, 200)
	attached = append(attached, path+"/drafts/files/"+proof[0].Stored)
	// A label deleted meanwhile does not keep the conversation from opening.
	label := labelChat(t, c, path)
	c.call("PUT", path+"/stars", map[string]any{"events": []int64{c.view(path).Items[0].ID}, "on": true}, 200)
	attached = append(attached, "/api/stars")
	original := read()
	c.stop()
	c = startConsole(t, j.home, j.profile, model)
	c.waitCleanup()
	usage := beforeArchiving(t, c, path)
	c.call("POST", path+"/archive", nil, 200)
	c.call("POST", task+"/archive", nil, 200)
	usage()
	chatPack, taskPack := c.waitPack(filepath.Base(path)), c.waitPack(j.id)
	c.call("DELETE", label, nil, 200)
	data, err := os.ReadFile(chatPack)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(chatPack, data[:len(data)/2], 0600); err != nil {
		t.Fatal(err)
	}
	failure := c.call("GET", path, nil, 500)
	if !strings.Contains(string(failure), "되살리기 실패") {
		t.Fatalf("missing restore error: %s", failure)
	}
	repo := oneArchivePath(t, j.home, "projects", "*", "internal.git")
	listRefs := func() string {
		t.Helper()
		refs, err := testdir.Git(repo, "for-each-ref", "--format=%(refname)", "refs/theora/"+j.id+"/")
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(refs)
	}
	if got := listRefs(); got != "" {
		t.Fatalf("archived refs remain: %s", got)
	}
	c.call("GET", task, nil, 200)
	if listRefs() == "" || !bytes.Equal(before, c.call("GET", session, nil, 200)) || !bytes.Equal(originalPatch, c.call("GET", patch, nil, 200)) {
		t.Fatal("restored session, ref or patch changed")
	}
	if err = os.WriteFile(chatPack, data, 0600); err != nil {
		t.Fatal(err)
	}
	view := c.view(path)
	if len(view.Items) < 2 || lastAnswer(view) != "Edition ready." || !slices.EqualFunc(original, read(), bytes.Equal) {
		t.Fatal("restored words, star, reply or attachment changed")
	}
	if got := c.call("GET", path+"/drafts", nil, 200); !bytes.Equal(got, unsent) {
		t.Fatalf("restored words not sent: %s, want %s", got, unsent)
	}
	usage()
	if len(view.Sides) != 0 {
		t.Fatalf("side questions came back: %+v", view.Sides)
	}
	checkPacksGone(t, c, path, chatPack, taskPack)
}

// A failed archive leaves the questions, and a successful one keeps their calls under the parent.
func beforeArchiving(t *testing.T, c *testConsole, path string) func() {
	t.Helper()
	events := c.events(t.Context(), "")
	for _, closed := range []bool{true, false} {
		var side struct{ ID string }
		if err := json.Unmarshal(c.call("POST", path+"/side", wire{"text": "Aside", "model": modelTarget("openai", "chat")}, 200), &side); err != nil {
			t.Fatal(err)
		}
		asked := "/api/conversations/" + side.ID
		c.waitReply(events, asked, "Edition ready.")
		if closed {
			c.call("PUT", asked+"/side", wire{"closed": true}, 200)
		}
	}
	roles := func() []byte { return c.call("GET", "/api/usage?by=role", nil, 200) }
	before := roles()
	if !bytes.Contains(before, []byte(`"key":"side"`)) {
		t.Fatal(string(before))
	}
	db := policyDB(t, c.home)
	if _, err := db.Exec(`CREATE TRIGGER refuse_archive BEFORE UPDATE OF archived_at ON item_lifetimes BEGIN SELECT raise(ABORT,'not now'); END`); err != nil {
		t.Fatal(err)
	}
	c.call("POST", path+"/archive", nil, 400)
	if _, err := db.Exec("DROP TRIGGER refuse_archive"); err != nil {
		t.Fatal(err)
	}
	if len(c.view(path).Sides) != 1 || !bytes.Equal(before, roles()) {
		t.Fatal("failed archive changed questions or usage")
	}
	return func() {
		t.Helper()
		if got := roles(); !bytes.Equal(got, before) {
			t.Fatalf("usage changed: %s, want %s", got, before)
		}
	}
}

// checkPacksGone checks that what was opened has no pack any more, and that a conversation leaves nothing once it is deleted.
func checkPacksGone(t *testing.T, c *testConsole, path string, packs ...string) {
	t.Helper()
	for _, pack := range packs {
		if _, err := os.Stat(pack); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("pack after restore %s: %v", pack, err)
		}
	}
	c.call("POST", path+"/archive", nil, 200)
	c.call("POST", "/api/archives/delete", map[string][]string{"ids": {filepath.Base(path)}}, 200)
	if n := policyRows(t, policyDB(t, c.home), "SELECT count(*) FROM rewound"); n != 0 {
		t.Fatalf("rows of a deleted conversation: %d", n)
	}
}

func labelChat(t *testing.T, c *testConsole, path string) string {
	t.Helper()
	var label struct{ ID int64 }
	if err := json.Unmarshal(c.call("POST", "/api/labels", map[string]string{"name": "Print"}, 200), &label); err != nil {
		t.Fatal(err)
	}
	c.call("PUT", "/api/places", map[string]any{"ids": []string{filepath.Base(path)}, "label": label.ID}, 200)
	return fmt.Sprintf("/api/labels/%d", label.ID)
}

func checkArchivedResume(t *testing.T) {
	t.Parallel()
	j := deepHomeJob(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	j.onPlan = func(context.Context) error { cancel(); return context.Canceled }
	if err := taskRunner(t, j.home, j.profile, j.id, j.answer())(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupt run: %v", err)
	}
	c := startConsole(t, j.home, j.profile, "")
	c.waitCleanup()
	path := "/api/tasks/" + j.id
	c.call("POST", path+"/archive", nil, 200)
	c.waitPack(j.id)
	c.call("GET", path, nil, 200)
	j.onPlan = nil
	j.finish()
	if !bytes.Contains(c.call("GET", path, nil, 200), []byte(`"end_reason":"passed"`)) {
		t.Fatal("changes from the reopened Task were not applied")
	}
}

// checkUncompressed has compressing fail. The conversation is archived all the same, opens with all it had, is compressed by the
// console that starts next, and leaves nothing when it is deleted.
func checkUncompressed(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) { return testdir.Text("Edition ready."), nil })
	c := startConsole(t, home, profile, model)
	c.waitCleanup()
	path, links := archiveChat(t, c, projectRepo(t))
	proof := c.attach(path, codex.File{Name: "proof.txt", Data: []byte("Second proof\n")})
	c.call("PUT", path+"/drafts", map[string]any{"input": map[string]any{"text": "Compare it with this", "files": proof}}, 200)
	links = append(links, path+"/drafts", path+"/drafts/files/"+proof[0].Stored)
	read := func() (kept [][]byte) {
		for _, link := range links {
			kept = append(kept, c.call("GET", link, nil, 200))
		}
		return kept
	}
	original, id := read(), filepath.Base(path)
	dir := oneArchivePath(t, home, "projects", "*", "conversations", id)
	pack := filepath.Join(home, "archive", filepath.Base(filepath.Dir(filepath.Dir(dir))), id+".tar.gz")
	archive := func() {
		t.Helper()
		if err := os.MkdirAll(pack, 0700); err != nil { // A folder in its place keeps the pack from its name once.
			t.Fatal(err)
		}
		c.call("POST", path+"/archive", nil, 200)
		c.call("GET", path+"?refresh=1", nil, 409)
		c.waitResult("why it is not compressed", func() bool {
			return strings.Contains(string(c.call("GET", "/api/health", nil, 200)), "압축하지 못해")
		})
	}
	reopen := func(how string) {
		t.Helper()
		if view := c.view(path); lastAnswer(view) != "Edition ready." || !slices.EqualFunc(original, read(), bytes.Equal) {
			t.Fatalf("%s: something of the conversation changed", how)
		}
		if strings.Contains(string(c.call("GET", "/api/health", nil, 200)), "압축하지 못해") {
			t.Errorf("%s: still told of", how)
		}
	}
	archive()
	reopen("opened before it was compressed")
	archive()
	c.stop()
	c = startConsole(t, home, profile, model)
	c.waitPack(id)
	reopen("compressed by the next console")
	archive()
	c.call("POST", "/api/archives/delete", map[string][]string{"ids": {id}}, 200)
	for _, pattern := range []string{dir, filepath.Join(filepath.Dir(pack), "*"), filepath.Join(filepath.Dir(pack), ".*")} {
		if left, err := filepath.Glob(pattern); err != nil || len(left) != 0 {
			t.Errorf("left after deleting: %v %v", left, err)
		}
	}
}

// deepHomeJob places the Theora home so that the Task's run folder is about
// 205 characters long wherever the checkout lies, unless it is deeper already.
// Reopening then rebuilds Git folders past Git for Windows' 220-character limit
// for a Git folder it is handed and reads loose objects past MAX_PATH.
func deepHomeJob(t *testing.T) *consoleJob {
	t.Helper()
	home, profile := testdir.Home(t)
	repo := projectRepo(t)
	key, err := taskloop.ProjectKey(repo)
	if err != nil {
		t.Fatal(err)
	}
	run := filepath.Join(home, "projects", key, "runs", "T-1-20060102T150405.000000000Z")
	if pad := 205 - len(run); pad > 1 {
		home = filepath.Join(testdir.New(t), strings.Repeat("h", pad-1))
		if _, err = taskloop.PrepareHome(home); err != nil {
			t.Fatal(err)
		}
	}
	configureModel(t, home, profile)
	return consoleAddJob(t, home, profile, repo)
}

func oneArchivePath(t *testing.T, parts ...string) string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(parts...))
	if err != nil || len(paths) != 1 {
		t.Fatalf("expected one file for %v: %v (%v)", parts, paths, err)
	}
	return paths[0]
}

// archiveChat opens a conversation whose first words carry a picture and a text file,
// and returns it with the links to both.
func archiveChat(t *testing.T, c *testConsole, repo string) (string, []string) {
	t.Helper()
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Y9Zl1sAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	var created struct{ ID string }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	c.listChatModels()
	data := c.call("POST", "/api/conversations", map[string]any{"model": modelTarget("openai", "chat"), "project": repo, "text": "Read the attached edition",
		"files": c.attach("/api", codex.File{Name: "cover.png", Data: png}, codex.File{Name: "edition.txt", Data: []byte("First edition\n")})}, 200)
	if err = json.Unmarshal(data, &created); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + created.ID
	c.waitReply(events, path, "Edition ready.")
	for _, item := range c.view(path).Items {
		if len(item.Images) > 0 && len(item.Files) > 0 {
			return path, []string{item.Images[0], item.Files[0].URL}
		}
	}
	t.Fatal("missing image or file")
	return "", nil
}

// checkWorktreeStays has a repository made in a worktree, whose commits nothing would keep, also where Git ignores all.
// checkWorktreeStays has a person clear and archive while something in the worktree would be lost: a repository in there, or
// the words of a commit whose hook goes on.
func checkWorktreeStays(t *testing.T, c *testConsole, events consoleEvents, path string) {
	t.Helper()
	folder := c.view(path).Folder
	git := func(args ...string) string { return mustGit(t, folder, args...) }
	hook, end := git("rev-parse", "--path-format=absolute", "--git-path", "hooks/pre-commit"), filepath.Join(testdir.New(t), "end")
	testdir.Write(t, hook, "#!/bin/sh\necho held\nuntil [ -e '"+filepath.ToSlash(end)+"' ]; do sleep 0.1; done\n")
	if err := os.Chmod(hook, 0755); err != nil {
		t.Fatal(err)
	}
	var list struct{ Next conversation.NextCommit }
	c.get(path+"/diff?range=work", &list)
	asked, leave := context.WithCancel(t.Context())
	defer leave()
	go c.requestFor(asked, "POST", path+"/commit", map[string]any{"message": "what they wrote", "sum": list.Next.Sum}, 200)
	waitConsole(t, events, "the hook", func() bool {
		c.get(path+"/diff?range=work", &list)
		return list.Next.Running != nil && *list.Next.Running == "held"
	})
	leave()
	for _, way := range []string{"archive", "clear-worktree"} {
		if said := c.call("POST", path+"/"+way, nil, 400); !strings.Contains(string(said), "커밋하는 중") {
			t.Errorf("%s: %s", way, said)
		}
	}
	testdir.Write(t, end, "")
	waitConsole(t, events, "the commit", func() bool {
		var after struct{ Next conversation.NextCommit }
		c.get(path+"/diff?range=work", &after)
		return after.Next.Running == nil
	})
	if words := git("log", "-1", "--format=%s"); words != "what they wrote" {
		t.Errorf("committed %q", words)
	}
	git("reset", "--quiet", "--soft", "HEAD~1")
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"inner", "node_modules/inner"} {
		inner := filepath.Join(folder, filepath.FromSlash(name))
		if err := testdir.Seed(inner, map[string]string{"theirs.txt": "theirs\n"}); err != nil {
			t.Fatal(err)
		}
		c.call("POST", path+"/archive", nil, 400)
		c.call("POST", path+"/clear-worktree", nil, 400)
		if out, err := testdir.Git(inner, "log", "--format=%H"); err != nil || out == "" {
			t.Error(out, err)
		}
		if err := os.RemoveAll(inner); err != nil {
			t.Fatal(err)
		}
	}
	// What the person has Git say nothing of is only there too. One with nothing of its own keeps nothing from going.
	inner := filepath.Join(folder, "inner")
	git("clone", "--quiet", git("rev-parse", "--path-format=absolute", "--git-common-dir"), inner)
	mustGit(t, inner, "config", "status.showUntrackedFiles", "no")
	stays := func(what, file, text, mark, back string) {
		t.Helper()
		if mark != "" {
			mustGit(t, inner, "update-index", mark, file)
			defer mustGit(t, inner, "update-index", back, file)
		}
		file = filepath.Join(inner, file)
		was, _ := os.ReadFile(file)
		testdir.Write(t, file, text)
		c.call("POST", path+"/archive", nil, 400)
		c.call("POST", path+"/clear-worktree", nil, 400)
		if got, err := os.ReadFile(file); err != nil || string(got) != text {
			t.Errorf("%s: %q %v", what, got, err)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if was != nil {
			testdir.Write(t, file, string(was))
		}
	}
	stays("a new file", "note.txt", "note\n", "", "")
	stays("a file skipped", "price.txt", "mine\n", "--skip-worktree", "--no-skip-worktree")
	stays("a file taken for unchanged", "price.txt", "mine\n", "--assume-unchanged", "--no-assume-unchanged")
}

// Archiving a conversation removes its worktree. Its next words bring back what was not committed there, and take nothing that
// is not its own.
func checkWorktreeBack(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	repo := filepath.Join(testdir.New(t), "shop")
	if err := testdir.Seed(repo, map[string]string{"price.txt": "one\n", ".gitignore": ".env\nnode_modules/\n"}); err != nil {
		t.Fatal(err)
	}
	model := testdir.ModelServer(t, func(_ *http.Request, q codex.Request) (codex.Response, error) {
		for _, item := range slices.Backward(q.Items) {
			if words, err := json.Marshal(item); err == nil && bytes.Contains(words, []byte("Go on")) {
				return testdir.Text("Going on."), nil
			}
		}
		return testdir.Text("Ready."), nil
	})
	c := startConsole(t, home, profile, model)
	c.waitCleanup()
	c.listChatModels()
	events := c.events(t.Context(), "")
	var made struct{ ID string }
	if err := json.Unmarshal(c.call("POST", "/api/conversations", map[string]any{"model": modelTarget("openai", "chat"), "project": repo, "text": "Look", "apart": map[string]any{}}, 200), &made); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + made.ID
	c.waitReply(events, path, "Ready.")
	folder, outside := c.view(path).Folder, testdir.New(t)
	// Another that works there too leaves with less than comes after.
	var fork struct{ ID string }
	if err := json.Unmarshal(c.call("POST", path+"/fork", map[string]int64{"answer": lines(c.view(path), "assistant")[0].ID}, 200), &fork); err != nil {
		t.Fatal(err)
	}
	beside := "/api/conversations/" + fork.ID
	testdir.Write(t, filepath.Join(folder, "price.txt"), "early\n")
	c.call("POST", beside+"/archive", nil, 200)
	left := map[string]string{"price.txt": "two and more\n", "new.txt": "new\n", ".env": "KEY=1\n"}
	testdir.Write(t, filepath.Join(folder, "price.txt"), "two\n")
	if out, err := testdir.Git(folder, "add", "price.txt"); err != nil {
		t.Fatal(out, err)
	}
	for name, text := range left {
		testdir.Write(t, filepath.Join(folder, name), text)
	}
	testdir.Write(t, filepath.Join(folder, "node_modules", "a.js"), "a\n")
	testdir.Write(t, filepath.Join(outside, "theirs.txt"), "theirs\n")
	linkFolder(t, filepath.Join(folder, "node_modules", "linked"), outside)

	checkWorktreeStays(t, c, events, path)
	gone := func() {
		waitDirectory(t, filepath.Dir(repo), "the worktree to go", func() int {
			if _, err := os.Stat(filepath.Dir(folder)); errors.Is(err, os.ErrNotExist) {
				return 0
			}
			return 1
		})
	}
	c.call("POST", path+"/clear-worktree", nil, 200)
	gone()
	c.view(beside)
	c.sendMessage(beside, "Go on")
	c.waitReply(events, beside, "Going on.")
	if got, err := os.ReadFile(filepath.Join(c.view(beside).Folder, "price.txt")); err != nil || string(got) != left["price.txt"] || c.view(path).Folder != c.view(beside).Folder {
		t.Errorf("the one that left first came back to %q %v", got, err)
	}
	c.call("POST", beside+"/archive", nil, 200)
	c.call("POST", path+"/archive", nil, 200)
	gone()
	testdir.Write(t, filepath.Join(folder, "price.txt"), "theirs\n") // Another folder takes the place.
	c.view(path)
	c.sendMessage(path, "Go on")
	c.waitReply(events, path, "Going on.")
	back := c.view(path).Folder
	if staged, err := testdir.Git(back, "show", ":price.txt"); err != nil || strings.TrimSpace(staged) != "two" {
		t.Errorf("staged: %q %v", staged, err)
	}
	for file, want := range map[string]string{filepath.Join(outside, "theirs.txt"): "theirs\n", filepath.Join(folder, "price.txt"): "theirs\n",
		filepath.Join(back, "price.txt"): left["price.txt"], filepath.Join(back, "new.txt"): left["new.txt"], filepath.Join(back, ".env"): left[".env"]} {
		if got, err := os.ReadFile(file); err != nil || string(got) != want {
			t.Errorf("%s: %q %v, want %q", file, got, err, want)
		}
	}
}
