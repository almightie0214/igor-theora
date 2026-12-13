package main_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/unix"
)

// In a private installation, opening the entry module blocks until the
// writer supplies EOF. A connected writer proves Node reached the import.
func blockStartup(t *testing.T) func() (*os.File, error) {
	t.Helper()
	shim, err := exec.LookPath("theora-srt")
	if err != nil {
		t.Fatal(err)
	}
	cli, err := os.ReadFile(shim)
	if err != nil {
		t.Fatal(err)
	}
	root := testdir.New(t)
	dist := filepath.Join(root, "dist")
	testdir.Write(t, filepath.Join(root, "package.json"), `{"type":"module"}`)
	testdir.Write(t, filepath.Join(dist, "cli.js"), string(cli))
	if err := os.Chmod(filepath.Join(dist, "cli.js"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("dist/cli.js", filepath.Join(root, "theora-srt")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dist, "index.js")
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))
	return func() (*os.File, error) {
		// The kernel completes this open only when a reader opens the FIFO.
		return os.OpenFile(path, os.O_WRONLY, 0)
	}
}

func TestSRTTemporaryWorkerHome(t *testing.T) {
	testdir.SRT(t)
	for _, kind := range []string{"plain", "git", "both"} {
		t.Run(kind, func(t *testing.T) {
			temp := testdir.New(t)
			if kind == "git" {
				temp = projectRepo(t)
			}
			t.Setenv("TMPDIR", temp)
			repo := projectRepo(t)
			if kind == "both" {
				repo = temp
			}
			c := homeConsole(t, repo)
			c.repo = temp
			c.sandboxOpen()
			c.sandboxSend("Cover temp", testdir.CallReply("shell", "command", "echo scope > note.txt"))
			got := c.sandboxResult("Cover temp")
			if kind == "both" {
				if !strings.Contains(got, "함께 겹쳐 격리할 수 없음") {
					t.Fatal(got)
				}
				return
			}
			if !strings.Contains(got, "exit_code=0") {
				t.Fatal(got)
			}
			checkExternalState(t, c, repo)
		})
	}
}

func checkExternalState(t *testing.T, c *sandboxChat, repo string) {
	t.Helper()
	first := c.path
	c.repo = repo
	c.sandboxOpen()
	c.sandboxSend("Second worker", testdir.CallReply("shell", "command", `echo "$HOME" > worker-home`))
	if got := c.sandboxResult("Second worker"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	path, err := os.ReadFile(filepath.Join(repo, "worker-home"))
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(strings.TrimSpace(string(path)), ".gitconfig")
	before, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	c.path = first
	c.sandboxSend("Try other HOME", testdir.CallReply("shell", "command", fmt.Sprintf("echo forbidden > %q", config)))
	if got := c.sandboxResult("Try other HOME"); !strings.Contains(got, "exit_code=") || strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	if after, err := os.ReadFile(config); err != nil || string(after) != string(before) {
		t.Fatalf("worker config changed: %s %v", after, err)
	}
}

func TestSRTReplacedWorkerHomeParent(t *testing.T) {
	testdir.SRT(t)
	outer := projectRepo(t)
	tmp := filepath.Join(outer, "outer", "tmp")
	if err := os.MkdirAll(tmp, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	repo := projectRepo(t)
	c := homeConsole(t, repo)
	c.repo = outer
	c.sandboxOpen()
	c.sandboxSend("Open outer repository", testdir.CallReply("shell", "command", "echo scope > note.txt"))
	if got := c.sandboxResult("Open outer repository"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	var parent string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "theora-sandbox-state-") {
			parent = entry.Name()
		}
	}
	if parent == "" {
		t.Fatal("worker state parent missing")
	}
	// Replace the ancestor from the host, even on kernels that prevent a
	// sandboxed process from renaming a directory containing a bind mount.
	if err := os.Rename(filepath.Dir(tmp), filepath.Join(outer, "previous")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, parent), 0700); err != nil {
		t.Fatal(err)
	}
	c.repo = repo
	c.sandboxOpen()
	c.sandboxSend("Refuse replacement", testdir.CallReply("shell", "command", "echo not-allowed > unexpected"))
	if got := c.sandboxResult("Refuse replacement"); !strings.Contains(got, "처음 기록한 폴더와 다름") {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(repo, "unexpected")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestSRTStartHookLeavesChild(t *testing.T) {
	testdir.SRT(t)
	home, profile := configuredHome(t)
	testdir.Write(t, filepath.Join(home, "plugins", "example", "hooks", "hooks.json"), `{"hooks":{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"sleep 10 & echo hook-ready"}]}]}}`)
	s := chatOpen(t, home, profile, projectRepo(t), testdir.Check(testdir.Text("Ready"), func(req codex.Request) {
		if !testdir.ContainsText(req, "hook-ready") {
			t.Error("successful hook output missing")
		}
	}))
	for _, item := range s.view(s.path).Items {
		if item.Kind == "notice" && strings.Contains(item.Text, "시작 훅") {
			t.Fatal(item.Text)
		}
	}
}
