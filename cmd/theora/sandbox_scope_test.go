package main_test

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestSRTConversationWriteScope(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	other, untouched := projectRepo(t), projectRepo(t)
	c := actionConsole(t, testdir.Steps(
		testdir.Fixed(scoreReply("read_only", 0.99)),
		testdir.Check(riskScores(0.1, 0.1, 1), func(req codex.Request) {
			state := actionState(t, req)
			if !strings.Contains(strings.ToLower(state.Scope), strings.ToLower(other)) {
				t.Errorf("review: %+v", state)
			}
		}),
	))
	c.sandboxOpen()
	c.sandboxSend("Read", testdir.CallReply("shell", "command", "echo read-only"))
	if got := c.sandboxResult("Read"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	testdir.CheckGrants(t, []string{c.repo})
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "auto"}, 200)
	nested := filepath.Join(c.repo, "missing", "nested")
	c.sandboxSend("Create in repository", testdir.CallReply("shell", "command", "echo scope > ../../root.txt", "dir", nested))
	if out := c.sandboxResult("Create in repository"); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	checkScopeFile(t, c.repo, "root.txt")
	for _, dir := range []string{c.repo, other} {
		word := "Write " + dir
		c.sandboxSend(word, testdir.CallReply("shell", "command", "echo scope > note.txt", "dir", dir))
		if got := c.sandboxResult(word); !strings.Contains(got, "exit_code=0") {
			t.Fatal(got)
		}
		checkScopeFile(t, dir, "note.txt")
	}
	waitBoxes(t, c.home, c.profile, 1)
	blocked := filepath.Join(untouched, "unapproved")
	c.sandboxSend("No access", testdir.CallReply("shell", "command", fmt.Sprintf("echo bad > %q", filepath.ToSlash(blocked))))
	if got := c.sandboxResult("No access"); strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	if _, err := os.Stat(blocked); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "default"}, 200)
	c.sandboxSend("Create in approved repository", testdir.CallReply("shell", "command", "echo scope > note.txt", "dir", filepath.Join(c.repo, "approved")))
	pending := c.sandboxPending()
	if strings.Contains(pending.Scope, "쓰기 허락") || !strings.Contains(strings.ToLower(pending.Scope), strings.ToLower(other)) {
		t.Fatal(pending)
	}
	c.sandboxAnswer(pending, "allow_once")
	c.sandboxResult("Create in approved repository")
	checkScopeFile(t, c.repo, "approved/note.txt")
	newDir := filepath.Join(testdir.New(t), "new", "nested")
	for _, answer := range []string{"deny", "allow_once"} {
		c.sandboxSend(answer, testdir.CallReply("shell", "command", "echo scope > note.txt", "dir", newDir))
		p := c.sandboxPending()
		if !strings.Contains(p.Scope, "만들고 쓰기 허락") {
			t.Fatal(p)
		}
		if _, err := os.Stat(newDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		c.sandboxAnswer(p, answer)
		c.sandboxResult(answer)
	}
	checkScopeFile(t, newDir, "note.txt")
	c.call("POST", c.path+"/archive", nil, 200)
	testdir.CheckGrants(t, []string{c.repo, other, newDir})
	checkScopeFile(t, newDir, "note.txt")
}

func checkScopeFile(t *testing.T, dir, name string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || strings.TrimSpace(string(data)) != "scope" {
		t.Fatalf("%s/%s: %q %v", dir, name, data, err)
	}
}

func plainFolderChat(t *testing.T) *sandboxChat {
	t.Helper()
	testdir.SRT(t)
	base := ownFolder(t)
	c := actionConsole(t, testdir.Fixed(scoreReply("read_only", 0.99)))
	c.repo = filepath.Join(base, "projects")
	for _, name := range []string{"child", "second"} {
		dir := filepath.Join(c.repo, name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.CopyFS(dir, os.DirFS(filepath.Join(fixtureDir, "seed"))); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	c.mode = "auto"
	c.sandboxOpen()
	return c
}

func TestSRTCreateUnderPlainFolder(t *testing.T) {
	t.Parallel()
	c := plainFolderChat(t)
	c.sandboxSend("Create", testdir.CallReply("shell", "command", "mkdir new && echo scope > new/a.txt"))
	if got := c.sandboxResult("Create"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	checkScopeFile(t, c.repo, "new/a.txt")
	const read, text = "sort child/CLAUDE.md", "Check the project files."
	c.sandboxSend("Read", testdir.CallReply("shell", "command", read))
	if got := c.sandboxResult("Read"); !strings.Contains(got, text) {
		t.Fatal(got)
	}
	for _, name := range []string{"child/blocked", "second/.git/hooks/post-commit"} {
		c.sandboxSend(name, testdir.CallReply("shell", "command", "echo blocked > "+name))
		if got := c.sandboxResult(name); strings.Contains(got, "exit_code=0") {
			t.Fatal(got)
		}
		if _, err := os.Stat(filepath.Join(c.repo, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	c.closeSandboxes("second/.git/hooks/post-commit")
	testdir.CheckGrants(t, []string{c.repo})
	checkScopeFile(t, c.repo, "new/a.txt")
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "default"}, 200)
	c.sandboxSend("Read after closing", testdir.CallReply("shell", "command", read))
	if got := c.sandboxResult("Read after closing"); !strings.Contains(got, text) {
		t.Fatal(got)
	}
	testdir.CheckGrants(t, []string{c.repo})
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "auto"}, 200)
	c.sandboxSend("Write again", testdir.CallReply("shell", "command", "echo scope > next.txt"))
	if got := c.sandboxResult("Write again"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	checkScopeFile(t, c.repo, "next.txt")
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
	testdir.CheckGrants(t, []string{c.repo})
}

// Adding write access to an existing repository must preserve the parent's
// create-only access and leave its other existing children protected.
func TestSRTWriteRepositoryUnderPlainFolder(t *testing.T) {
	t.Parallel()
	c := plainFolderChat(t)
	child := filepath.Join(c.repo, "child")
	c.sandboxSend("Create in parent", testdir.CallReply("shell", "command", "echo scope > parent.txt"))
	if got := c.sandboxResult("Create in parent"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	checkScopeFile(t, c.repo, "parent.txt")
	c.sandboxSend("Write in child", testdir.CallReply("shell", "command", "echo scope > note.txt", "dir", child))
	if got := c.sandboxResult("Write in child"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	checkScopeFile(t, child, "note.txt")
	c.sandboxSend("Keep parent access", testdir.CallReply("shell", "command", "echo scope > ../another.txt", "dir", child))
	if got := c.sandboxResult("Keep parent access"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	checkScopeFile(t, c.repo, "another.txt")
	c.sandboxSend("Protect sibling", testdir.CallReply("shell", "command", "echo blocked > ../second/blocked.txt", "dir", child))
	if got := c.sandboxResult("Protect sibling"); strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(c.repo, "second", "blocked.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	c.call("POST", c.path+"/archive", nil, 200)
	testdir.CheckGrants(t, []string{c.repo, child})
	checkScopeFile(t, child, "note.txt")
}

func boxParent(t *testing.T, home, profile string) string {
	t.Helper()
	if runtime.GOOS != "windows" {
		return filepath.Join(home, "sandbox")
	}
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(profile, "theora-sandbox-state-"+account.Uid)
}

// closeSandboxes has the person go back over the last word. The session ends, its sandboxes close, and the conversation still
// holds the repository.
func (c *sandboxChat) closeSandboxes(word string) {
	c.t.Helper()
	c.goBack(c.path, startedTurn(c.t, c.view(c.path), word), "talk", 200)
	waitBoxes(c.t, c.home, c.profile, 0)
}

func waitBoxes(t *testing.T, home, profile string, want int) {
	t.Helper()
	dir := boxParent(t, home, profile)
	waitDirectory(t, dir, fmt.Sprintf("%d sandboxes", want), func() int {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		count := 0
		for _, entry := range entries {
			if entry.IsDir() {
				count++
			}
		}
		return max(count-want, want-count)
	})
}

// A notification only prompts a read. Renew the idle budget when the
// distance to the expected result reaches a new low, never for churn.
func waitDirectory(t *testing.T, dir, what string, remaining func() int, removing ...string) {
	t.Helper()
	next, closeWatch, err := watchDirectory(dir, removing)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && remaining() == 0 {
			return
		}
		t.Fatal(err)
	}
	defer func() {
		if err := closeWatch(); err != nil {
			t.Error(err)
		}
	}()
	const idle = 30 * time.Second
	best := remaining()
	deadline := time.Now().Add(idle)
	for best > 0 {
		left := time.Until(deadline)
		if left <= 0 {
			t.Fatalf("no progress for %s waiting for %s in %s", idle, what, dir)
		}
		err := next(left)
		if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("waiting for %s in %s: %v", what, dir, err)
		}
		if n := remaining(); n < best {
			best = n
			deadline = time.Now().Add(idle)
		}
	}
}

// Without the runtime, conversations still work and startup still removes
// abandoned Task workspaces. Only the test command's search path changes.
func TestConversationWithoutSandboxRuntime(t *testing.T) {
	t.Parallel()
	dirs := slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(dir string) bool {
		for _, name := range []string{"theora-srt", "theora-srt.cmd"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return true
			}
		}
		return false
	})
	searchPath := "PATH=" + strings.Join(dirs, string(os.PathListSeparator))
	c := actionConsole(t, nil, searchPath)
	other, profile := testdir.Home(t)
	stale := filepath.Join(other, "theora-work", "abandoned")
	testdir.Write(t, filepath.Join(stale, "left"), "old")
	next := startConsole(t, other, profile, "", searchPath)
	next.waitCleanup()
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing runtime left an abandoned workspace", err)
	}
	c.mode = "auto"
	c.sandboxOpen()
	boxes := boxParent(t, c.home, c.profile)
	if _, err := os.Stat(boxes); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected eager startup: %v", err)
	}
	c.sandboxSend("Save", testdir.CallReply("write", "path", "nested/abc/note.txt", "content", "scope"))
	if out := c.sandboxResult("Save"); !strings.HasPrefix(out, "ok") {
		t.Fatal(out)
	}
	checkScopeFile(t, c.repo, "nested/abc/note.txt")
	if _, err := os.Stat(boxes); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file write started sandbox: %v", err)
	}
	for _, word := range []string{"Run", "Retry"} {
		c.sandboxSend(word, testdir.CallReply("shell", "command", "echo unexpected > escaped.txt"))
		got := c.sandboxResult(word)
		if !strings.Contains(got, "샌드박스를 띄우지 못함") || !strings.Contains(got, "theora-srt") {
			t.Fatal(got)
		}
	}
	if _, err := os.Stat(filepath.Join(c.repo, "escaped.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	waitBoxes(t, c.home, c.profile, 0)
	checkGitPlaceholder(t, c.repo, false)
	count := 0
	for _, it := range c.view(c.path).Items {
		if it.Kind == "notice" && strings.Contains(it.Text, "샌드박스를 띄우지 못함:") && strings.Contains(it.Text, "theora-srt") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("startup notices: %d", count)
	}
	c.call("POST", c.path+"/archive", nil, 200)
}

// Both an ordinary starting folder and a Git checkout can contain the console home.
func TestSRTSandboxHomeProtection(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"plain", "git"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			testdir.SRT(t)
			repo := testdir.New(t)
			if kind == "git" {
				repo = projectRepo(t)
			}
			c := homeConsole(t, repo, testdir.New(t))
			home := c.home
			c.sandboxOpen()
			c.sandboxSend("First session", testdir.CallReply("shell", "command", "echo scope > note.txt"))
			if got := c.sandboxResult("First session"); !strings.Contains(got, "exit_code=0") {
				t.Fatal(got)
			}
			records, err := filepath.Glob(filepath.Join(home, "data", "sandbox-records", "theora-sandbox-*.json"))
			if err != nil || len(records) != 1 {
				t.Fatalf("records: %v %v", records, err)
			}
			before, err := os.ReadFile(records[0])
			if err != nil {
				t.Fatal(err)
			}
			c.repo = repo
			c.sandboxOpen()
			c.sandboxSend("Second session", testdir.CallReply("shell", "command", "echo scope > note.txt"))
			if got := c.sandboxResult("Second session"); !strings.Contains(got, "exit_code=0") {
				t.Fatal(got)
			}
			checkScopeFile(t, repo, "note.txt")
			c.sandboxSend("Try another record", testdir.CallReply("shell", "command", fmt.Sprintf("echo forged > %q", filepath.ToSlash(records[0]))))
			// Linux masks a denied directory with an empty tmpfs. Only the
			// host file can tell whether a write reached the cleanup record.
			if got := c.sandboxResult("Try another record"); !strings.Contains(got, "exit_code=") {
				t.Fatal(got)
			}
			if after, err := os.ReadFile(records[0]); err != nil || string(after) != string(before) {
				t.Fatalf("changed cleanup record: %s %v", after, err)
			}
			checkDeniedHomeWrite(t, c)
			c.quit()
			if entries, err := os.ReadDir(filepath.Dir(records[0])); err != nil || len(entries) != 0 {
				t.Fatalf("leftover records: %v %v", entries, err)
			}
		})
	}
}

func homeConsole(t *testing.T, repo, temp string) *sandboxChat {
	t.Helper()
	home := filepath.Join(repo, ".theora")
	if _, err := taskloop.PrepareHome(home); err != nil {
		t.Fatal(err)
	}
	_, profile := testdir.Home(t)
	configureModel(t, home, profile)
	roles := allRoles(modelTarget("openai", "chat"))
	roles.Judge = []config.Target{modelTarget("openai", "judge")}
	writeSettings(t, home, roles)
	provider := make(chatProvider)
	judge := testdir.Check(riskScores(1, 0, 1), func(req codex.Request) {
		if !strings.EqualFold(actionState(t, req).Dir, home) {
			t.Error("wrong reviewed directory")
		}
	})
	server := testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{"chat": provider.chatServe, "judge": judge}))
	api := startConsole(t, home, profile, server, "TMPDIR="+temp, "TEMP="+temp, "TMP="+temp)
	c := &sandboxChat{testConsole: api, home: home, profile: profile, repo: projectRepo(t), mode: "auto", eventsCh: api.events(t.Context(), ""), provider: provider}
	return c
}

func checkDeniedHomeWrite(t *testing.T, c *sandboxChat) {
	t.Helper()
	home := c.home
	c.sandboxSend("Write inside home", testdir.CallReply("shell", "command", "echo blocked > blocked.txt", "dir", home))
	p := c.sandboxPending()
	if !strings.Contains(p.Reason, "치명적인 작업") {
		t.Fatal(p)
	}
	c.sandboxAnswer(p, "allow_once")
	if got := c.sandboxResult("Write inside home"); !strings.Contains(got, "exit_code=") || strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(home, "blocked.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}

}

// Start again with the protected identity intact but the OS temp tree cleared.
func TestSRTRecreateWorkerHomeParent(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	temp := testdir.New(t)
	repo := projectRepo(t)
	for _, step := range []string{"initial", "after cleanup", "reuse"} {
		c := homeConsole(t, repo, temp)
		c.repo = repo
		c.sandboxOpen()
		if step == "after cleanup" {
			startTogether(t, c)
		} else {
			c.sandboxSend(step, testdir.CallReply("shell", "command", "echo scope > note.txt"))
			if got := c.sandboxResult(step); !strings.Contains(got, "exit_code=0") {
				t.Fatal(got)
			}
		}
		checkScopeFile(t, repo, "note.txt")
		c.quit()
		if step == "initial" {
			parents, err := filepath.Glob(filepath.Join(temp, "theora-sandbox-state-*"))
			if err != nil || len(parents) != 1 {
				t.Fatalf("worker parent: %q %v", parents, err)
			}
			if err := os.Remove(parents[0]); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(c.home, "data", "sandbox-parent.id")); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Release both first shell calls together after the OS temp cleanup.
func startTogether(t *testing.T, c *sandboxChat) {
	t.Helper()
	other := *c
	other.sandboxOpen()
	c.sendMessage(c.path, "First")
	first := receive(t, c.provider, c.eventsCh, "first shell request")
	c.sendMessage(other.path, "Second")
	second := receive(t, c.provider, c.eventsCh, "second shell request")
	first.reply <- testdir.CallReply("shell", "command", "echo scope > note.txt")
	second.reply <- testdir.CallReply("shell", "command", "echo scope > other.txt")
	for range 2 {
		req := receive(t, c.provider, c.eventsCh, "shell result")
		if got := testdir.ToolOutput(req.input, ""); !strings.Contains(got, "exit_code=0") {
			t.Fatal(got)
		}
		req.reply <- testdir.Text("Done.")
	}
	c.waitReply(c.eventsCh, c.path, "Done.")
	c.waitReply(c.eventsCh, other.path, "Done.")
	checkScopeFile(t, c.repo, "other.txt")
}
