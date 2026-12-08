package main_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 99: restarting the console clears the old session's folders and write grants, and reports a locked file while remaining available.
func TestSRTProcessConsoleCleanup(t *testing.T) {
	t.Parallel()
	t.Run("previous session", func(t *testing.T) { t.Parallel(); processRestartSession(t, false) })
	if runtime.GOOS == "windows" {
		t.Run("locked file", func(t *testing.T) { t.Parallel(); processRestartSession(t, true) })
	}
}

func processRestartSession(t *testing.T, locked bool) {
	t.Helper()
	home, profile := testdir.Home(t)
	repo := chatRepo(t)
	testdir.SRT(t)
	chatConfig(t, home, profile)
	c, box, worker := processSessionFolders(t, home, profile, repo)
	marker := filepath.Join(box, "unfinished-note.txt")
	if locked {
		file, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := file.Close(); err != nil {
				t.Error(err)
			}
			if err := processForgetLockedGrants(home, repo); err != nil {
				t.Error(err)
			}
		})
	}
	c.stop()
	restarted, _, lines := processLoggedConsole(t, home, profile, "")
	restarted.get("/api/tasks", new([]any))
	for _, dir := range []string{worker, box} {
		if locked && dir == box {
			continue
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("session folder after restart: %s: %v", dir, err)
		}
	}
	// testdir.SRT checks persistent grants while the test's project still exists.
	if locked {
		for {
			line := processReceive(t, lines, "locked file diagnostic")
			if strings.Contains(line, filepath.Base(marker)) && strings.Contains(line, "정리") {
				break
			}
		}
	}
}

func processSessionFolders(t *testing.T, home, profile, repo string) (*testConsole, string, string) {
	t.Helper()
	// The host worker publishes a link to long output. The sandbox shell reports
	// its temporary folder. Neither path has to be inferred from the home layout.
	testdir.Write(t, filepath.Join(repo, "meeting.txt"), strings.Repeat("Meeting notes.\n", 1024))
	read, boxed := "cat meeting.txt", `sh -c 'echo "$TMPDIR" > session-temp.txt'`
	if runtime.GOOS == "windows" {
		read, boxed = "type meeting.txt", `cmd /c "echo %TEMP%>session-temp.txt"`
	}
	hostPath := make(chan string, 1)
	model := testdir.ModelServer(t, func(_ *http.Request, q codex.Request) (codex.Response, error) {
		for _, i := range q.Items {
			if _, tail, ok := strings.Cut(i.Output, "full output in "); ok {
				path, _, _ := strings.Cut(tail, " ...]")
				select {
				case hostPath <- filepath.Dir(path):
				default:
				}
				return testdir.TaskReply(codex.Item{Kind: "message", Role: "assistant", Text: "Saved the session paths."}), nil
			}
			if i.Kind == "function_call_output" && strings.Contains(i.Output, "error:") {
				return testdir.TaskReply(codex.Item{Kind: "message", Role: "assistant", Text: i.Output}), nil
			}
		}
		return testdir.TaskReply(testdir.TaskCall("shell", "command", read), testdir.TaskCall("shell", "command", boxed)), nil
	})
	c := startConsole(t, home, profile, model)
	c.call("PUT", "/api/conversations/mode", map[string]string{"mode": "auto"}, 200)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := c.createConversation(repo, "Read the meeting notes and record the session temporary folder.")
	waitConsole(t, events, "session commands", func() bool {
		var v conversation.View
		c.get(path, &v)
		if v.Pending != nil {
			t.Fatalf("session command: %s", v.Pending.Reason)
		}
		if v.Status == "error" {
			t.Fatal(v.Error)
		}
		return v.Status == "idle"
	})
	data, err := os.ReadFile(filepath.Join(repo, "session-temp.txt"))
	if err != nil {
		t.Fatal(err)
	}
	box, worker := strings.TrimSpace(string(data)), processReceive(t, hostPath, "host worker output")
	for _, dir := range []string{box, worker} {
		rel, err := filepath.Rel(home, dir)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			t.Fatalf("unexpected session folder: %q", dir)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Fatal(err)
		}
	}
	return c, box, worker
}
