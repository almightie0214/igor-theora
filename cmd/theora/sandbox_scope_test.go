package main_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestSRTConversationWriteScope(t *testing.T) {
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
	for _, dir := range []string{c.repo, other} {
		word := "Write " + dir
		c.sandboxSend(word, testdir.CallReply("shell", "command", "echo scope > note.txt", "dir", dir))
		if got := c.sandboxResult(word); !strings.Contains(got, "exit_code=0") {
			t.Fatal(got)
		}
		checkScopeFile(t, dir, "note.txt")
	}
	blocked := filepath.Join(untouched, "unapproved")
	c.sandboxSend("No access", testdir.CallReply("shell", "command", fmt.Sprintf("echo bad > %q", filepath.ToSlash(blocked))))
	if got := c.sandboxResult("No access"); strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	if _, err := os.Stat(blocked); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "default"}, 200)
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

func TestSRTCreateUnderPlainFolder(t *testing.T) {
	testdir.SRT(t)
	base := testdir.New(t)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.ToSlash(base))
	c := actionConsole(t, testdir.Fixed(scoreReply("read_only", 0.99)))
	c.repo = filepath.Join(base, "projects")
	for _, name := range []string{"first", "second"} {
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
	c.sandboxSend("Create", testdir.CallReply("shell", "command", "mkdir new && echo scope > new/a.txt"))
	if got := c.sandboxResult("Create"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	checkScopeFile(t, c.repo, "new/a.txt")
	for _, name := range []string{"first/blocked", "second/.git/hooks/post-commit"} {
		c.sandboxSend(name, testdir.CallReply("shell", "command", "echo blocked > "+name))
		if got := c.sandboxResult(name); strings.Contains(got, "exit_code=0") {
			t.Fatal(got)
		}
		if _, err := os.Stat(filepath.Join(c.repo, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	c.call("PUT", "/api/sandbox/settings", map[string]int{"idle_seconds": 1}, 200)
	waitBoxes(t, c.home, 0)
	testdir.CheckGrants(t, []string{c.repo})
	checkScopeFile(t, c.repo, "new/a.txt")
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "default"}, 200)
	c.sandboxSend("Read after closing", testdir.CallReply("shell", "command", "echo read-only"))
	if got := c.sandboxResult("Read after closing"); !strings.Contains(got, "exit_code=0") {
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

func waitBoxes(t *testing.T, home string, want int) {
	t.Helper()
	until := time.Now().Add(30 * time.Second)
	for {
		entries, err := os.ReadDir(filepath.Join(home, "sandbox"))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) == want {
			return
		}
		if time.Now().After(until) {
			t.Fatalf("expected %d sandboxes, found %v", want, entries)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A missing fork must leave the session usable and the original installation alone.
func TestConversationWithoutSandboxRuntime(t *testing.T) {
	c := actionConsole(t, nil, func(repo string) {
		dirs := slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(dir string) bool {
			for _, name := range []string{"theora-srt", "theora-srt.cmd"} {
				if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
					return true
				}
			}
			return false
		})
		t.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
	})
	c.mode = "auto"
	c.sandboxOpen()
	boxes := filepath.Join(c.home, "sandbox")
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
	waitBoxes(t, c.home, 0)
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
