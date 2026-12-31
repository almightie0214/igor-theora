package main_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior F10: restoring a sandbox turn recovers local files, Git history and the original branch,
// including a ref whose name fits under Windows' path limit in the project but not in the turn
// backup, and a ref past the limit even in the project, where the person enabled long paths.
// The project is another owner's repository that only the person's global Git configuration
// trusts; backup and restore work, and restoring writes the project's refs as the person's Git
// would, running the hooks that configuration names. A ref the project hides from fetches
// stays.
func TestSRTConversationRestoreTurn(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	outside := filepath.Join(testdir.New(t), "outside")
	c, marker := hookedOtherOwnerConsole(t)
	defer c.stop()
	initial, err := testdir.Git(c.repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"branch", "saved"}, {"update-ref", "refs/hidden/kept", initial}} {
		if _, err := testdir.Git(c.repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	testdir.Write(t, filepath.Join(c.repo, "src", "note"), "uncommitted contents")
	testdir.Write(t, filepath.Join(c.repo, "change.cjs"), fmt.Sprintf(`const fs = require('node:fs');
const cp = require('node:child_process');
cp.execFileSync('git',['branch','-D','saved']);
fs.rmSync('src',{recursive:true});
try { fs.rmSync('.git',{recursive:true,force:true}) } catch(e) { console.log('git: '+e.code) }
try {fs.writeFileSync(%s,'changed')} catch(e) { console.log('outside: '+e.code) }
`, strconv.Quote(outside)))
	c.mode = "auto"
	c.sandboxOpen()
	long, longer := longRefs(t, c, initial)
	c.sandboxSend("Change checkout", testdir.CallReply("shell", "command", "node change.cjs"))
	reply := c.sandboxResult("Change checkout")
	if !strings.Contains(reply, "outside: EACCES") && !strings.Contains(reply, "outside: EPERM") && !strings.Contains(reply, "outside: EROFS") {
		t.Fatalf("outside write reason: %s", reply)
	}
	if _, err := os.Stat(outside); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside file: %v", err)
	}
	seq := restorableWord(t, c, "Change checkout")
	if err := os.Remove(marker); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	c.goBack(c.path, seq, "files", 200)
	if data, err := os.ReadFile(marker); err != nil || !strings.Contains(string(data), "committed") {
		t.Fatalf("restore ran no reference-transaction hook: %q %v", data, err)
	}
	data, err := os.ReadFile(filepath.Join(c.repo, "src", "note"))
	if err != nil || string(data) != "uncommitted contents" {
		t.Fatalf("restored files: %s %v", data, err)
	}
	checkRefs(t, c.repo, initial, "HEAD", "refs/heads/saved", "refs/hidden/kept", long, longer)
	// A locked config can survive a recursive delete. Also exercise complete
	// metadata loss after the sandbox has stopped, without weakening that lock.
	if err := os.Rename(filepath.Join(c.repo, ".git"), filepath.Join(testdir.New(t), "old-git")); err != nil {
		t.Fatal(err)
	}
	c.goBack(c.path, seq, "files", 200)
	checkRefs(t, c.repo, initial, "saved", "refs/hidden/kept", long, longer)
	restoreBroken(t, c, seq, func() { checkRefs(t, c.repo, initial, "HEAD", "saved", "refs/hidden/kept", long, longer) })
}

// restoreBroken goes back after a delete that a locked file stopped halfway: it can leave HEAD and take the rest.
func restoreBroken(t *testing.T, c *sandboxChat, seq int, checkGit func()) {
	t.Helper()
	for _, part := range []string{"refs", "objects"} {
		if err := errors.Join(os.RemoveAll(filepath.Join(c.repo, ".git", part)), os.RemoveAll(filepath.Join(c.repo, "src"))); err != nil {
			t.Fatal(err)
		}
		c.goBack(c.path, seq, "files", 200)
		checkGit()
		if data, err := os.ReadFile(filepath.Join(c.repo, "src", "note")); err != nil || string(data) != "uncommitted contents" {
			t.Fatalf("restored files without %s: %s %v", part, data, err)
		}
	}
}

// hookedOtherOwnerConsole starts a console on a project that only the person's global Git
// configuration trusts. That configuration names a reference-transaction hook which records
// each committed ref update in the returned file. The project's own configuration hides
// refs/hidden from fetches.
func hookedOtherOwnerConsole(t *testing.T) (*sandboxChat, string) {
	t.Helper()
	marker := filepath.Join(testdir.New(t), "ref-updates")
	repo := projectRepo(t)
	config, env := trustedOnlyGlobally(t, repo, "Global Author <global@localhost>")
	hooks := testdir.New(t)
	hook := "#!/bin/sh\n[ \"$1\" = committed ] && echo \"$1\" >> '" + filepath.ToSlash(marker) + "'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(hooks, "reference-transaction"), []byte(hook), 0700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"config", "--file", config, "core.hooksPath", filepath.ToSlash(hooks)}, {"config", "uploadpack.hideRefs", "refs/hidden"}} {
		if _, err := testdir.Git(repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	return actionConsoleForRepo(t, repo, nil, env...), marker
}

func checkRefs(t *testing.T, repo, want string, refs ...string) {
	t.Helper()
	for _, ref := range refs {
		if got, err := testdir.Git(repo, "-c", "core.longpaths=true", "rev-parse", ref); err != nil || got != want {
			t.Fatalf("restored %s: %s %v", ref, got, err)
		}
	}
}

// longRefs creates two refs. The first one's lock file stays within Windows'
// 259-character path limit in the project and exceeds it in the conversation's
// turn backup. The second exceeds it in the project too; Git creates it there
// with long paths enabled, as a person with that setting would.
func longRefs(t *testing.T, c *sandboxChat, commit string) (long, longer string) {
	t.Helper()
	backup := filepath.Join(oneArchivePath(t, c.home, "projects", "*", "conversations", filepath.Base(c.path)), "turns.git")
	const limit, room = 259, 20 // room keeps the project's directories clear of Git's shorter directory limit
	// Lock files: <repo>/.git/<name>.lock and <backup>/refs/turns/<seq>/<name without refs/>.lock, seq < 10.
	size := limit - room - len(c.repo) - len("/.git/.lock")
	if size < len("refs/long/x") || len(backup)+len("/refs/turns/1/.lock")+size-len("refs/") <= limit {
		t.Fatalf("paths do not allow a ref that only the backup cannot hold: repo %q, backup %q", c.repo, backup)
	}
	ref := func(prefix string, size int) string {
		name := prefix
		for len(name)+2 <= size {
			name += "/" + strings.Repeat("r", min(50, size-len(name)-1))
		}
		if _, err := testdir.Git(c.repo, "-c", "core.longpaths=true", "update-ref", name, commit); err != nil {
			t.Fatal(err)
		}
		return name
	}
	return ref("refs/long", size), ref("refs/longer", size+2*room)
}

// checkChanges reads the conversation's change view: each file's line counts.
func checkChanges(t *testing.T, c *testConsole, path, between string, from int, want ...string) {
	t.Helper()
	var got struct{ Files []conversation.ChangedFile }
	c.get(path+"/diff?range="+between, &got)
	var files []string
	for _, f := range got.Files {
		files = append(files, fmt.Sprintf("%s +%d -%d", f.Path, *f.Added, *f.Deleted))
	}
	if !slices.Equal(files, want) {
		t.Fatalf("changes of %s: %q, want %q", between, files, want)
	}
	var v conversation.View
	c.get(path, &v)
	if !slices.ContainsFunc(v.Turns, func(s conversation.TurnStart) bool { return s.Seq == from && s.At != "" }) {
		t.Fatalf("turn %d missing from the conversation's changed turns: %+v", from, v.Turns)
	}
}

func checkPatch(t *testing.T, c *testConsole, path, between, file, want string) {
	t.Helper()
	var got conversation.FileChange
	c.get(path+"/diff?range="+between+"&file="+url.QueryEscape(file), &got)
	if got.Patch != want || got.Truncated {
		t.Fatalf("patch of %s in %s = %q, want %q", file, between, got.Patch, want)
	}
}

func restorableWord(t *testing.T, c *sandboxChat, text string) int {
	t.Helper()
	return changedTurn(t, c.view(c.path), text)
}

// changedTurn finds the turn that a word began, to which a person can go back, with the files that it changed.
func changedTurn(t *testing.T, v conversation.View, text string) int {
	t.Helper()
	seq := startedTurn(t, v, text)
	if !slices.ContainsFunc(v.Turns, func(s conversation.TurnStart) bool { return s.Seq == seq }) {
		t.Fatalf("cannot put back the files that %q changed", text)
	}
	return seq
}

// stuckTurn checks that the files that a word changed cannot be put back, and that the person hears why.
func stuckTurn(t *testing.T, c *testConsole, path, text string) {
	t.Helper()
	seq := startedTurn(t, c.view(path), text)
	if look := c.lookBack(path, seq); look.Stuck == "" {
		t.Fatalf("a turn without backup offers to restore: %+v", look)
	}
	c.goBack(path, seq, "files", 400)
}

func (c *testConsole) lookBack(path string, seq int) (look conversation.RewindLook) {
	c.t.Helper()
	c.get(fmt.Sprintf("%s/rewind?seq=%d", path, seq), &look)
	return look
}

// goBack goes back to the start of a turn as a person does who has seen what that changes.
func (c *testConsole) goBack(path string, seq int, what string, want int) (back conversation.WentBack) {
	c.t.Helper()
	out := c.call("POST", path+"/rewind", conversation.RewindWish{Seq: seq, What: what, Last: c.lookBack(path, seq).Last}, want)
	if want == 200 {
		if err := json.Unmarshal(out, &back); err != nil {
			c.t.Fatal(err)
		}
	}
	return back
}

// Behavior F11: archiving and reopening preserve turn backups; deleting the archive removes them.
// Behavior: the change view shows each turn and the whole conversation from the turn backups
// of a Git project; archiving keeps the backups and deleting the archive removes them.
func TestSRTConversationTurnBackups(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := sandboxConsole(t)
	c.mode = "auto"
	testdir.Write(t, filepath.Join(c.repo, "note"), "before")
	c.sandboxOpen()
	c.sandboxSend("Change note", testdir.CallReply("write", "path", "note", "content", "after"))
	c.sandboxResult("Change note")
	seq := restorableWord(t, c, "Change note")
	c.sandboxSend("Add extra", testdir.CallReply("write", "path", "extra", "content", "one\ntwo"))
	c.sandboxResult("Add extra")
	next := restorableWord(t, c, "Add extra")
	checkChanges(t, c.testConsole, c.path, "turn:"+strconv.Itoa(seq), seq, "note +1 -1")
	checkChanges(t, c.testConsole, c.path, "turn:"+strconv.Itoa(next), next, "extra +2 -0")
	checkChanges(t, c.testConsole, c.path, "all", seq, "extra +2 -0", "note +1 -1")
	checkPatch(t, c.testConsole, c.path, "turn:"+strconv.Itoa(seq), "note", "@@ -1,1 +1,1 @@\n-before\n\\ No newline at end of file\n+after\n\\ No newline at end of file\n")
	// Links made meanwhile show their target text, as Git records them, also one to a folder.
	shared := testdir.New(t)
	if err := os.Symlink(shared, filepath.Join(c.repo, "lib")); err != nil {
		t.Logf("the OS refused to create a symbolic link, so the link cases are skipped: %v", err)
	} else {
		if err := os.Symlink("note", filepath.Join(c.repo, "note-link")); err != nil {
			t.Fatal(err)
		}
		checkChanges(t, c.testConsole, c.path, "all", seq, "extra +2 -0", "lib +1 -0", "note +1 -1", "note-link +1 -0")
		checkPatch(t, c.testConsole, c.path, "all", "lib", "@@ -0,0 +1,1 @@\n+"+shared+"\n\\ No newline at end of file\n")
	}
	c.stop()
	console := startConsole(t, c.home, c.profile, "")
	console.waitCleanup()
	id := filepath.Base(c.path)
	backup := oneArchivePath(t, c.home, "projects", "*", "conversations", id, "turns.git")
	console.call("POST", c.path+"/archive", nil, 200)
	pack := oneArchivePath(t, c.home, "archive", "*", id+".tar.gz")
	console.view(c.path) // opens it again
	console.goBack(c.path, seq, "files", 200)
	data, err := os.ReadFile(filepath.Join(c.repo, "note"))
	if err != nil || string(data) != "before" {
		t.Fatalf("archived turn restored %q: %v", data, err)
	}
	console.call("POST", c.path+"/archive", nil, 200)
	console.call("POST", "/api/archives/delete", map[string][]string{"ids": {id}}, 200)
	for _, path := range []string{backup, pack} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("deleted backup %s: %v", path, err)
		}
	}
	console.call("GET", c.path, nil, 404)
}

// Behavior: when a turn's backup fails its commands still run. The conversation says once
// that the turn cannot be restored, keeps no partial backup, and backs up the next turn again.
// A new session that carries on the same turn after a provider failure does not try again,
// even when the cause has gone: a late backup would not hold the state before the turn.
func TestConversationRunsTurnWithoutBackup(t *testing.T) {
	t.Parallel()
	c := actionConsole(t, testdir.Fixed(riskScores(0.1, 0.1, 0.1)))
	c.mode = "full"
	c.sandboxOpen()
	// A ref named refs/snapshots lets the project's refs into the backup, then blocks the turn's snapshot ref.
	backup := blockSnapshots(t, c)
	const word, more, lost = "Run two commands", "Keep going", "이 턴은 되돌릴 수 없음 · 턴 백업 실패: "
	c.sendMessage(c.path, word)
	req := receive(t, c.provider, c.eventsCh, word)
	for i, name := range []string{"first", "second"} {
		call := testdir.Call("shell", "command", "echo "+name+"-ran")
		req.reply <- testdir.Reply(call)
		req = receive(t, c.provider, c.eventsCh, name+" command result")
		if out := testdir.ToolOutput(req.input, call.CallID); !strings.Contains(out, "exit_code=0") || !strings.Contains(out, name+"-ran") {
			t.Fatalf("%s command: %s", name, out)
		}
		// The model hears it with the first result and not again.
		if n := countText(req.input.Items, lost); n != 1 {
			t.Fatalf("model saw the lost turn %d times after the %s command: %+v", n, name, req.input.Items)
		}
		if i == 0 {
			req = failTurnSession(t, c, req, backup, more)
		}
	}
	req.reply <- testdir.Text("Both ran.")
	checkLostTurn(t, c, backup, lost, word, more)
	c.sandboxSend("Run again", testdir.CallReply("shell", "command", "echo third-ran"))
	if out := c.sandboxResult("Run again"); !strings.Contains(out, "third-ran") {
		t.Fatal(out)
	}
	restorableWord(t, c, "Run again")
}

// blockSnapshots plants a ref named refs/snapshots in the conversation's turn backup.
// The project's refs still go in, then the turn's snapshot ref conflicts with it.
func blockSnapshots(t *testing.T, c *sandboxChat) string {
	t.Helper()
	backup := filepath.Join(oneArchivePath(t, c.home, "projects", "*", "conversations", filepath.Base(c.path)), "turns.git")
	if err := os.Mkdir(backup, 0700); err != nil {
		t.Fatal(err)
	}
	blocker, err := testdir.Git(backup, "init", "--bare", "--template=", ".")
	if err == nil {
		blocker, err = testdir.Git(backup, "commit-tree", "4b825dc642cb6eb9a060e54bf8d69288fbee4904", "-m", "blocker")
	}
	if err == nil {
		_, err = testdir.Git(backup, "update-ref", "refs/snapshots", blocker)
	}
	if err != nil {
		t.Fatal(err)
	}
	return backup
}

// failTurnSession ends the conversation's session in the middle of the turn with a provider
// failure and removes the cause of the failed backup. The next word starts a new session
// that carries on the same turn.
func failTurnSession(t *testing.T, c *sandboxChat, req chatRequest, backup, word string) chatRequest {
	t.Helper()
	req.reply <- codex.Response{Status: "failed", Error: "fixture provider failure", ErrorCode: "invalid_request"}
	waitConsole(t, c.eventsCh, "session error", func() bool {
		var v conversation.View
		c.get(c.path, &v)
		return v.Status == "error"
	})
	if _, err := testdir.Git(backup, "update-ref", "-d", "refs/snapshots"); err != nil {
		t.Fatal(err)
	}
	c.sendMessage(c.path, word)
	return receive(t, c.provider, c.eventsCh, word)
}

func checkLostTurn(t *testing.T, c *sandboxChat, backup, lost string, words ...string) {
	t.Helper()
	s := chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}
	v := s.chatFinish(words[len(words)-1])
	notices := slices.DeleteFunc(slices.Clone(v.Items), func(i conversation.Item) bool { return i.Kind != "notice" || !strings.HasPrefix(i.Text, lost) })
	if len(notices) != 1 || !strings.Contains(notices[0].Text, "refs/snapshots") {
		t.Fatalf("lost turn notices: %+v", notices)
	}
	stuckTurn(t, c.testConsole, c.path, words[0])
	if refs, err := testdir.Git(backup, "for-each-ref", "--format=%(refname)"); err != nil || refs != "" {
		t.Fatalf("backup refs after the failed turn: %q %v", refs, err)
	}
	if records, err := filepath.Glob(filepath.Join(backup, "turns", "*")); err != nil || len(records) != 0 {
		t.Fatalf("turn records after the failed turn: %v %v", records, err)
	}
}

func countText(items []codex.Item, text string) int {
	n := 0
	for _, i := range items {
		n += strings.Count(i.Text, text) + strings.Count(i.Output, text)
	}
	return n
}

// restoreTwice goes back to the start of a turn, brings back what was there right before, and goes back again.
func restoreTwice(c *testConsole, path string, seq int, read func() string) {
	c.t.Helper()
	before := read()
	c.goBack(path, seq, "files", 200)
	c.call("POST", lastUndo(c, path), map[string]any{}, 200)
	if after := read(); after != before {
		c.t.Fatalf("brought back:\n%s\nbefore the restore:\n%s", after, before)
	}
	c.goBack(path, seq, "files", 200)
}

func lastUndo(c *testConsole, path string) string {
	c.t.Helper()
	var kept struct{ Undos []conversation.Undo }
	c.get(path+"/undo", &kept)
	if len(kept.Undos) == 0 {
		c.t.Fatal("nothing to bring back")
	}
	return fmt.Sprintf("%s/undo/%d", path, kept.Undos[0].N)
}

// keepsWrittenSince brings back a copy over what the person wrote since, which must not be lost, and goes back to nothing
// when what is there now cannot be kept first.
func keepsWrittenSince(t *testing.T, c *sandboxChat, seq int) {
	t.Helper()
	path := filepath.Join(c.repo, "note")
	check := func(want string) {
		t.Helper()
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("note = %q, want %q: %v", got, want, err)
		}
	}
	undo := lastUndo(c.testConsole, c.path)
	testdir.Write(t, path, "written since")
	c.call("POST", undo, map[string]any{}, 409)
	check("written since")
	c.call("POST", undo, map[string]any{"sure": true}, 200)
	undo = lastUndo(c.testConsole, c.path)
	c.call("POST", undo, map[string]any{}, 200)
	check("written since")
	n, err := strconv.Atoi(undo[strings.LastIndexByte(undo, '/')+1:])
	if err != nil {
		t.Fatal(err)
	}
	backup := oneArchivePath(t, c.home, "projects", "*", "conversations", filepath.Base(c.path), "turns.git")
	testdir.Write(t, filepath.Join(backup, "turns", fmt.Sprintf("u%d.json", n+2), "in the way"), "")
	c.goBack(c.path, seq, "files", 400)
	check("written since")
}

// Restore both sides of the first commit, including a commit only HEAD names. What a restore took back comes back whole.
func TestSRTConversationRestoreHead(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := sandboxConsole(t)
	c.mode = "auto"
	git := func(args ...string) string {
		t.Helper()
		out, err := testdir.Git(c.repo, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	git("symbolic-ref", "HEAD", "refs/heads/new")
	// Others work in these two folders of the project, one of which is made only after the backup.
	own, other := filepath.Join(c.repo, "own"), filepath.Join(c.repo, ".claude", "worktrees", "other")
	if err := testdir.Seed(own, map[string]string{"chapter": "old"}); err != nil {
		t.Fatal(err)
	}
	elsewhereStays := func(dir string) {
		t.Helper()
		if data, err := os.ReadFile(filepath.Join(dir, "chapter")); err != nil || string(data) != "written since" {
			t.Fatalf("the file of another checkout in the project: %q %v", data, err)
		}
	}
	c.sandboxOpen()
	seq := 0
	restore := func(word string, change func()) {
		t.Helper()
		c.sandboxSend(word, testdir.CallReply("write", "path", "note", "content", word))
		c.sandboxResult(word)
		seq = restorableWord(t, c, word)
		change()
		restoreTwice(c.testConsole, c.path, seq, func() string {
			return git("status", "--porcelain=v2", "--branch", "--untracked-files=all") + git("for-each-ref") + git("stash", "list") + git("diff") + git("diff", "--cached")
		})
		if staged := git("diff", "--cached", "--name-only"); staged != "" {
			t.Fatalf("staged by nobody: %s", staged)
		}
	}
	// The commit goes that has it, though the file stays as it is.
	testdir.Write(t, filepath.Join(c.repo, "kept"), "since before the turn")
	restore("Before first commit", func() {
		git("add", "note", "kept")
		git("commit", "-m", "first")
		testdir.Write(t, filepath.Join(c.repo, "note"), "half")
		testdir.Write(t, filepath.Join(c.repo, "new"), "staged")
		git("add", "note", "new")
		testdir.Write(t, filepath.Join(c.repo, "note"), "all")
		testdir.Write(t, filepath.Join(own, "chapter"), "written since")
	})
	elsewhereStays(own)
	if err := os.RemoveAll(own); err != nil {
		t.Fatal(err)
	}
	if got := git("symbolic-ref", "HEAD"); got != "refs/heads/new" {
		t.Fatal(got)
	}
	if _, err := testdir.Git(c.repo, "rev-parse", "--verify", "HEAD"); err == nil {
		t.Fatal("first commit survived restore")
	}
	git("checkout", "--force", "--detach", "main")
	git("commit", "--allow-empty", "-m", "detached")
	head := git("rev-parse", "HEAD")
	git("branch", "theora/task")
	git("update-ref", "refs/remotes/origin/main", head)
	var put, elsewhere string
	restore("Detached commit", func() {
		git("checkout", "main")
		git("branch", "later")
		testdir.Write(t, filepath.Join(c.repo, "note"), "put aside by the person")
		git("stash", "push", "--include-untracked")
		put = git("rev-parse", "stash@{0}")
		git("worktree", "add", "-b", "elsewhere", other)
		testdir.Write(t, filepath.Join(other, "chapter"), "written since")
		if _, err := testdir.Git(other, "commit", "--allow-empty", "-m", "elsewhere"); err != nil {
			t.Fatal(err)
		}
		elsewhere = git("rev-parse", "elsewhere")
		git("update-ref", "refs/remotes/origin/main", elsewhere)
		git("branch", "--force", "theora/task", elsewhere)
	})
	checkRefs(t, c.repo, head, "HEAD")
	// What is not of this folder alone stays: what the person put aside, what a remote has, and the work of other folders.
	checkRefs(t, c.repo, put, "stash@{0}")
	checkRefs(t, c.repo, elsewhere, "elsewhere", "theora/task", "refs/remotes/origin/main")
	elsewhereStays(other)
	if got := git("rev-parse", "--abbrev-ref", "HEAD"); got != "HEAD" {
		t.Fatal(got)
	}
	if git("branch", "--list", "later") != "" {
		t.Fatal("branch created during the turn survived restore")
	}
	keepsWrittenSince(t, c, seq)
	c.repo = other
	c.sandboxOpen()
	checkLinkedRestore(t, c.repo, elsewhere, restore)
}

// checkLinkedRestore sees a folder that shares its repository go back on its own branch alone.
func checkLinkedRestore(t *testing.T, linked, before string, restore func(word string, change func())) {
	t.Helper()
	var since string
	restore("Linked folder", func() {
		var errs []error
		git := func(args ...string) string {
			out, err := testdir.Git(linked, args...)
			errs = append(errs, err)
			return out
		}
		git("commit", "--allow-empty", "-m", "since")
		since = git("rev-parse", "HEAD")
		git("branch", "--force", "main", since)
		git("branch", "made", since)
		git("tag", "made", since)
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
	})
	checkRefs(t, linked, before, "HEAD", "refs/heads/elsewhere")
	checkRefs(t, linked, since, "main", "refs/heads/made", "refs/tags/made")
}
