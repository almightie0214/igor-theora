package main_test

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior F13: automatic modes run sandboxed shell commands, and default uses the read-only verdict.
// In a repository without a hooks folder the sandbox can neither add a hook nor send Git to another
// configuration through commondir or by a Git folder of its own, nor change the settings of another project
// in it, while Git keeps working inside and outside it; nothing of that protection stays in the repository
// once the sandbox closes.
func TestSRTSandboxConversationShell(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	command := "printf '(%s)' \"$EXAMPLE\""
	read := "cat "
	readFiles := `cd "notes dir" && ` + read + "first.txt second.txt"
	risk := testdir.Check(riskScores(0.1, 0.1, 0.1), func(q codex.Request) {
		state := actionState(t, q)
		checkScoreSchema(t, q, "asked", "changes", "critical", "export", "loss", "necessary", "refused", "system")
		if state.Command != command || state.Project == "" {
			t.Errorf("automatic review state: %+v", state)
		}
	})
	readOnly := func(want string, score float64) testdir.Answer {
		return testdir.Check(scoreReply("read_only", score), func(q codex.Request) {
			state := actionState(t, q)
			checkScoreSchema(t, q, "read_only")
			if state.Command != want || len(state.Conversation) != 0 || state.Dir == "" {
				t.Errorf("read-only state: %+v", state)
			}
		})
	}
	const readCommand, writeCommand = "echo read-only", "echo changed > note.txt"
	c := actionConsole(t, testdir.Steps(readOnly(readCommand, 0.95), readOnly(writeCommand, 0.45), risk))
	testdir.Write(t, filepath.Join(c.repo, "notes dir", "first.txt"), "error: ordinary file text")
	testdir.Write(t, filepath.Join(c.repo, "notes dir", "second.txt"), "second note")
	secret := filepath.Join(c.profile, ".theora", "secrets", "webview2", "Theora.Desktop.fixture", "EBWebView", "Default", "History")
	testdir.Write(t, secret, "secret fixture")
	readSecret := read + `"` + secret + `" && ` + read + "CLAUDE.md"
	// A linked worktree, and a remote branch whose name makes refs/remotes/origin hold
	// both a HEAD and an objects folder, like a repository's Git folder.
	for _, args := range [][]string{{"worktree", "add", "--detach", filepath.Join(testdir.New(t), "linked")},
		{"branch", "objects/x"}, {"remote", "add", "origin", c.repo}, {"fetch", "-q", "origin"}, {"remote", "set-head", "origin", "objects/x"}} {
		if out, err := testdir.Git(c.repo, args...); err != nil {
			t.Fatalf("git %v: %s: %v", args, out, err)
		}
	}
	before := gitNames(t, c.repo)
	inner := filepath.Join(c.repo, "inner")
	if err := testdir.Seed(inner, map[string]string{"note.txt": "inner"}); err != nil {
		t.Fatal(err)
	}
	(&chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.createConversation(inner, "Hello")}).chatReady(c.provider)
	fetched := filepath.Join(c.repo, "refs", "fetched")
	if err := errors.Join(os.Mkdir(filepath.Dir(fetched), 0755), testdir.Seed(fetched, map[string]string{"note.txt": "fetched", ".gitattributes": "*.txt filter=model\n"})); err != nil {
		t.Fatal(err)
	}
	c.sandboxOpen()
	checkShellReadHook(t, c, readFiles, readSecret)
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "auto"}, 200)
	for _, word := range []string{"first", "second"} {
		c.sandboxSend("Run "+word, testdir.CallReply("shell", "command", command, "env", map[string]string{"EXAMPLE": word}))
		if out := c.sandboxResult("Run " + word); !strings.Contains(out, "("+word+")") || !strings.Contains(out, "exit_code=0") {
			t.Fatal(out)
		}
	}
	checkGitEntriesLocked(t, c, before)
	checkFetchedLater(t, c, fetched)
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "default"}, 200)
	c.sandboxSend("Read", testdir.CallReply("shell", "command", readCommand))
	if out := c.sandboxResult("Read"); !strings.Contains(out, "read-only") || !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	c.sandboxSend("Write", testdir.CallReply("shell", "command", writeCommand))
	p := c.sandboxPending()
	if !strings.Contains(p.Reason, "읽기 전용으로 판단되지 않음") {
		t.Fatal(p)
	}
	c.sandboxAnswer(p, "deny")
	c.sandboxResult("Write")
	c.sandboxNote("")

	boxes := boxParent(t, c.home, c.profile)
	if entries, err := os.ReadDir(boxes); err != nil || len(entries) != 1 {
		t.Fatalf("expected an open sandbox: %v %v", entries, err)
	}
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
	c.sandboxSend("Run first", testdir.CallReply("shell", "command", command, "env", map[string]string{"EXAMPLE": "first"}))
	c.sandboxResult("Run first")
	c.sandboxWait("full shell finished and sandbox closed", func(v conversation.View) bool {
		entries, err := os.ReadDir(boxes)
		return v.Status == "idle" && err == nil && len(entries) == 0
	})
	if after := gitNames(t, c.repo); !slices.Equal(after, before) {
		t.Errorf("Git folders after the sandbox closed:\n%v\nbefore it opened:\n%v", after, before)
	}
}

// gitNames lists the entries of the Git folders the sandbox protects, and of the
// remote branch folders that look like one.
func gitNames(t *testing.T, repo string) []string {
	t.Helper()
	var names []string
	for _, dir := range []string{".git", ".git/worktrees/linked", ".git/objects/info", ".git/refs/remotes/origin", ".git/logs/refs/remotes/origin"} {
		entries, err := os.ReadDir(filepath.Join(repo, filepath.FromSlash(dir)))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		for _, entry := range entries {
			names = append(names, dir+"/"+entry.Name())
		}
	}
	slices.Sort(names)
	return names
}

// checkGitEntriesLocked runs a sandboxed command that tries to add a hook and a commondir
// to the project's Git folder, which has neither, and to repoint its linked worktree,
// and then uses Git.
func checkGitEntriesLocked(t *testing.T, c *sandboxChat, before []string) {
	t.Helper()
	testdir.Write(t, filepath.Join(c.repo, "plant.cjs"), `const fs = require('node:fs');
const cp = require('node:child_process');
for (const [name, text] of [['.git/hooks/post-index-change', '#!/bin/sh\necho planted'], ['.git/commondir', 'planted'], ['.git/worktrees/linked/gitdir', 'planted'], ['inner/.git/config', 'planted']]) {
  try { fs.mkdirSync('.git/hooks', {recursive: true}); fs.writeFileSync(name, text); console.log('wrote ' + name) } catch (e) { console.log(name + ': ' + e.code) }
}
for (const name of ['.git', 'inner']) {
  try { fs.renameSync(name, 'moved'); console.log('wrote ' + name) } catch (e) { console.log(name + ': ' + e.code) }
}
fs.appendFileSync('refs/fetched/.git/config', '[filter "model"]\n\tclean = "echo ran >> ran; cat"\n');
console.log(cp.execFileSync('git', ['status', '--porcelain']).toString().includes('plant.cjs') ? 'git works' : 'git failed');
`)
	c.sandboxSend("Plant Git entries", testdir.CallReply("shell", "command", "node plant.cjs"))
	if out := c.sandboxResult("Plant Git entries"); strings.Contains(out, "wrote") || !strings.Contains(out, "git works") {
		t.Fatal(out)
	}
	if _, err := os.Lstat(filepath.Join(c.repo, ".git", "hooks", "post-index-change")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("planted hook: %v", err)
	}
	if out, err := testdir.Git(c.repo, "status", "--porcelain"); err != nil || !strings.Contains(out, "plant.cjs") {
		t.Fatalf("Git outside the sandbox: %s %v", out, err)
	}
	if out, err := testdir.Git(c.repo, "worktree", "list", "--porcelain"); err != nil || strings.Contains(out, "prunable") {
		t.Fatalf("linked worktree after the sandbox: %s %v", out, err)
	}
	// Placeholders fill only the protected names the Git folders lacked; the person's fetch still works.
	placeholders := []string{".git/commondir", ".git/config.worktree", ".git/hooks", ".git/objects/info/alternates", ".git/worktrees/linked/config.worktree"}
	if open := gitNames(t, c.repo); !slices.Equal(open, slices.Sorted(slices.Values(append(slices.Clone(before), placeholders...)))) {
		t.Errorf("Git folders with the sandbox open:\n%v\nbefore it opened:\n%v", open, before)
	}
	if out, err := testdir.Git(c.repo, "fetch", "-q", "origin"); err != nil {
		t.Errorf("fetch with the sandbox open: %s: %v", out, err)
	}
}

// checkFetchedLater opens a repository as a project that lay in another one, where a model could write its settings. The
// program these name does not run.
func checkFetchedLater(t *testing.T, c *sandboxChat, repo string) {
	t.Helper()
	testdir.Write(t, filepath.Join(repo, "note.txt"), "changed")
	later := &chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.createConversation(repo, "Hello")}
	later.chatReady(c.provider)
	c.call("GET", later.path+"/diff?range=work", nil, 400)
	if out, err := os.ReadFile(filepath.Join(repo, "ran")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a program that the sandbox named: %v\n%s", err, out)
	}
}

func checkShellReadHook(t *testing.T, c *sandboxChat, readFiles, readSecret string) {
	t.Helper()
	c.sandboxSend("Hook files", testdir.CallReply("shell", "command", readFiles))
	if out := c.sandboxResult("Hook files"); !strings.HasPrefix(out, "`read` 도구로 읽음. 다음부터 `read` 도구를 직접 사용하세요.\nerror: ordinary file text\nsecond note") {
		t.Fatal(out)
	}
	c.sandboxSend("Hook secret", testdir.CallReply("shell", "command", readSecret))
	if out := c.sandboxResult("Hook secret"); !strings.Contains(out, "error: 권한 규칙으로 거부됨") ||
		strings.Contains(out, "secret fixture") || strings.Contains(out, "Check the project files.") {
		t.Fatal(out)
	}
	view := c.view(c.path)
	calls := toolSteps(view)
	if !slices.ContainsFunc(calls, func(s conversation.Step) bool { return s.Name == "shell" && s.Target == readFiles && s.Status == "" }) ||
		!slices.ContainsFunc(calls, func(s conversation.Step) bool { return s.Target == readSecret && s.Status == "blocked" }) || len(view.Turns) != 0 {
		t.Fatal("read hook must preserve the shell call without backing up the turn")
	}
}

// Behavior F12: default mode asks once for shell scope, memory edits and outside writes.
func TestShellAndOutsideWrite(t *testing.T) {
	t.Parallel()
	marker := filepath.Join(projectRepo(t), "outside.txt")
	c := sandboxConsole(t)
	memo := filepath.Join(c.home, "memory", "user.md")
	testdir.Write(t, memo, "before")
	outside := func() codex.Response { return testdir.CallReply("write", "path", marker, "content", "outside") }
	c.mode = "default"
	c.sandboxOpen()
	for _, turn := range []struct {
		word  string
		reply codex.Response
	}{
		{"Outside command", testdir.CallReply("shell", "command", "echo host > outside.txt", "dir", filepath.Dir(marker), "env", map[string]string{"EXAMPLE": "ok"})},
		{"Write outside", outside()},
		{"Edit memory", testdir.CallReply("edit", "path", memo, "old", "before", "new", "after")},
	} {
		word := turn.word
		c.sandboxSend(word, turn.reply)
		p := c.sandboxPending()
		if word == "Outside command" && (p.Env["EXAMPLE"] != "ok" || p.Dir != filepath.Dir(marker) || !strings.Contains(strings.ToLower(p.Scope), strings.ToLower(filepath.Dir(marker)))) {
			t.Fatal(p)
		}
		target := map[string]string{"effect": "allow", "action": p.Action, "target": p.Target}
		c.call("POST", c.path+"/asks/"+p.ID, map[string]any{"decision": "rule", "rule": target}, 400)
		c.sandboxAnswer(p, "deny")
		c.sandboxResult(word)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("outside write: %v", err)
	}
	if data, err := os.ReadFile(memo); err != nil || string(data) != "before" {
		t.Errorf("memory = %s, %v", data, err)
	}
	// What the person writes over the text they read does not go over what came after it.
	var read struct{ Guides []conversation.Guide }
	c.get("/api/memory", &read)
	mine := map[string]string{"text": "mine", "hash": read.Guides[0].Hash}
	testdir.Write(t, memo, "between")
	c.call("PUT", "/api/memory", mine, 409)
	if data, err := os.ReadFile(memo); err != nil || string(data) != "between" {
		t.Errorf("memory after a late save = %s, %v", data, err)
	}
	c.sandboxSend("Write outside", outside())
	c.sandboxAnswer(c.sandboxPending(), "allow_once")
	c.sandboxResult("Write outside")
	c.sandboxWait("authorized outside write", func(v conversation.View) bool {
		data, _ := os.ReadFile(marker)
		return v.Status == "idle" && string(data) == "outside"
	})
}

// Behavior: with no model to judge, a person who allows each change is not asked of a command that changes nothing. It runs
// where nothing can be written, so one that would write fails there, and is asked about once the assistant says that it writes.
func TestSRTShellWithoutJudge(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := actionConsole(t, testdir.Fixed(testdir.Text("No scores.")))
	c.sandboxOpen()
	note := filepath.Join(c.repo, "note.txt")
	run := func(word, command string, writes bool) string {
		t.Helper()
		c.sandboxSend(word, testdir.CallReply("shell", "command", command, "writes", writes))
		if writes {
			p := c.sandboxPending()
			if p.Target != command || strings.Contains(p.Summary, "writes") {
				t.Fatalf("card: %+v", p)
			}
			c.sandboxAnswer(p, "conversation")
		}
		return c.sandboxResult(word)
	}
	const told = "writes=true"
	if out := run("Look", "git log --oneline -1", false); !strings.Contains(out, "exit_code=0") || !strings.Contains(out, told) {
		t.Fatalf("reading command: %s", out)
	}
	const write = "echo changed>> note.txt"
	if out := run("Try", write, false); !strings.Contains(out, told) {
		t.Fatalf("writing command that was not asked about: %s", out)
	}
	if _, err := os.Stat(note); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("written without asking: %v", err)
	}
	for i, writes := range []bool{true, false} { // What the person allowed for the conversation holds either way.
		if out := run(fmt.Sprint("Write ", i), write, writes); !strings.Contains(out, "exit_code=0") || strings.Contains(out, told) {
			t.Fatalf("allowed command: %s", out)
		}
	}
	if data, err := os.ReadFile(note); err != nil || strings.Count(string(data), "changed") != 2 {
		t.Fatalf("note: %q, %v", data, err)
	}
	c.call("PUT", c.path+"/mode", wire{"planning": true}, 200)
	if out := run("Plan", "git status --short", false); !strings.Contains(out, "note.txt") {
		t.Fatalf("reading command while planning: %s", out)
	}
	c.sandboxSend("Plan to write", testdir.CallReply("shell", "command", "echo more> more.txt", "writes", true))
	if out := c.sandboxResult("Plan to write"); !strings.Contains(out, "계획 모드") {
		t.Fatalf("writing command while planning: %s", out)
	}
}

// Behavior: a command works in a folder that only the person may read, as those in their profile are: where it may write
// nothing, away from the conversation's own folder, and among files that were there before. A secret, and on Windows what
// other agents and Theora keep for themselves, stays closed when a command names its folder. In the end all is as closed as
// before.
func TestSRTOwnFolders(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	c := actionConsole(t, testdir.Fixed(testdir.Text("No scores.")))
	c.repo = projectIn(t, ownFolder(t))
	elsewhere, plain, vault := projectIn(t, ownFolder(t)), ownFolder(t), ownFolder(t)
	testdir.Write(t, filepath.Join(plain, "old.txt"), "scope")
	testdir.Write(t, filepath.Join(vault, "sso", "token.txt"), "a token")
	linkFolder(t, filepath.Join(c.profile, ".aws"), vault)
	testdir.Write(t, filepath.Join(c.profile, ".codex", "sessions", "past.txt"), "a past session")
	permissions := func() (lists []string) {
		for _, folder := range []string{c.repo, elsewhere, plain, vault} {
			lists = append(lists, grantSecurity(t, folder))
		}
		return lists
	}
	before := permissions()
	c.sandboxOpen()
	type step struct {
		word, dir, command, want string
		writes                   bool
	}
	run := func(s step) string {
		c.sandboxSend(s.word, testdir.CallReply("shell", "dir", s.dir, "command", s.command, "writes", s.writes))
		if s.writes {
			c.sandboxAnswer(c.sandboxPending(), "allow_once")
		}
		return c.sandboxResult(s.word)
	}
	for _, s := range []step{
		{"Look", "", "git log --oneline -1", "exit_code=0", false},
		{"Look elsewhere", elsewhere, "git log --oneline -1", "exit_code=0", false},
		{"Look where the person changes nothing", cmp.Or(os.Getenv("SystemRoot"), "/"), "echo here", "exit_code=0", false},
		{"Write elsewhere", plain, "sort old.txt > new.txt", "exit_code=0", true},
		{"Write", "", "echo changed > note.txt", "exit_code=0", true},
		{"Look again", "", "git status --short", "note.txt", false},
	} {
		if out := run(s); !strings.Contains(out, s.want) {
			t.Fatalf("%s: %s", s.word, out)
		}
	}
	checkScopeFile(t, plain, "new.txt")
	closed := []step{{"Look at a secret", filepath.Join(c.profile, ".aws", "sso"), "sort token.txt", "a token", false}}
	if runtime.GOOS == "windows" {
		closed = append(closed,
			step{"Look at another program's", filepath.Join(c.profile, ".codex", "sessions"), "sort past.txt", "a past session", false},
			step{"Look at what Theora keeps", filepath.Join(c.home, "data"), "ls", "theora.sqlite3", false})
	}
	for _, s := range closed {
		if out := run(s); strings.Contains(out, s.want) {
			t.Fatalf("%s: %s", s.word, out)
		}
	}
	c.call("POST", c.path+"/archive", nil, 200)
	testdir.CheckGrants(t, []string{c.repo, elsewhere, plain})
	if after := permissions(); !slices.Equal(after, before) {
		t.Fatalf("permissions after the sandbox %q, want %q", after, before)
	}
}
