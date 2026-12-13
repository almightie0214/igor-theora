package main_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
	"golang.org/x/sys/unix"
)

// In a private installation, opening the entry module blocks until the
// writer supplies EOF. A connected writer proves Node reached the import.
func blockedModule(t *testing.T) string {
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
	return path
}

func connectModule(t *testing.T, path string) *os.File {
	t.Helper()
	until := time.Now().Add(30 * time.Second)
	for {
		fd, err := unix.Open(path, unix.O_WRONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if err == nil {
			return os.NewFile(uintptr(fd), path)
		}
		if !errors.Is(err, unix.ENXIO) || time.Now().After(until) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSRTCancelSandboxStartup(t *testing.T) {
	testdir.SRT(t)
	for _, action := range []string{"switch", "stall"} {
		t.Run(action, func(t *testing.T) {
			pipe := blockedModule(t)
			home, profile := configuredHome(t)
			testdir.WriteJSON(t, filepath.Join(home, "config", "theora.json"), map[string]any{
				"roles": allRoles(modelTarget("codex", "chat")), "no_progress_minutes": 0.025,
			})
			provider := make(chatProvider)
			api := startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
			c := &sandboxChat{testConsole: api, home: home, profile: profile, repo: projectRepo(t), mode: "auto", eventsCh: api.events(t.Context(), ""), provider: provider}
			c.sandboxOpen()
			c.sandboxSend(action, testdir.CallReply("shell", "command", "echo interrupted"))
			writer := connectModule(t, pipe)
			defer writer.Close()
			if action == "switch" {
				c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
			} else {
				// Keep transferring bytes for longer than the configured 1.5 s.
				until := time.Now().Add(2300 * time.Millisecond)
				for time.Now().Before(until) {
					if _, err := writer.WriteString(" "); err != nil {
						t.Fatalf("stopped while progressing: %v", err)
					}
					time.Sleep(100 * time.Millisecond)
				}
			}
			got := c.sandboxResult(action)
			if !strings.Contains(got, "error:") {
				t.Fatal(got)
			}
			waitBoxes(t, home, 0)
			var notice string
			for _, it := range c.view(c.path).Items {
				if it.Kind == "notice" && strings.Contains(it.Text, "샌드박스를 띄우지 못함") {
					notice = it.Text
				}
			}
			if action == "switch" && notice != "" {
				t.Fatal(notice)
			}
			if action == "stall" && (!strings.Contains(notice, "진전 없음") || !strings.Contains(notice, c.repo) || !strings.Contains(notice, "theora-srt")) {
				t.Fatalf("%q: %s", notice, got)
			}
		})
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
