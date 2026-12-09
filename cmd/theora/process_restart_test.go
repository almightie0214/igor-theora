package main_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 99: restarting the console clears the old session's folders and write grants, and reports a locked file while remaining available.
func TestSRTProcessConsoleCleanup(t *testing.T) {
	t.Parallel()
	t.Run("finished Task", func(t *testing.T) {
		t.Parallel()
		j := consoleNewJob(t)
		j.finish()
		dirs, err := filepath.Glob(filepath.Join(j.home, "projects", "*", "runs", j.id+"-*"))
		if err != nil || len(dirs) != 1 {
			t.Fatalf("Task run folder: %v: %v", dirs, err)
		}
		left := filepath.Join(dirs[0], "export", "leftover.txt")
		testdir.Write(t, left, "interrupted cleanup")
		c := startConsole(t, j.home, j.profile, "")
		c.get("/api/tasks/"+j.id, new(map[string]any))
		if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("finished Task export after restart: %v", err)
		}
	})
	t.Run("previous session", func(t *testing.T) { t.Parallel(); processRestartSession(t, false) })
	if runtime.GOOS == "windows" {
		t.Run("locked file", func(t *testing.T) { t.Parallel(); processRestartSession(t, true) })
	}
}

func processRestartSession(t *testing.T, locked bool) {
	t.Helper()
	home, profile := testdir.Home(t)
	repo := projectRepo(t)
	testdir.SRT(t)
	configureModel(t, home, profile)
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
	temp := filepath.Join(home, "config", ".fileio-"+strconv.Itoa(c.pid)+"-12345")
	testdir.Write(t, temp, "unfinished settings")
	liveTemp := filepath.Join(home, "config", ".fileio-"+strconv.Itoa(os.Getpid())+"-12345")
	testdir.Write(t, liveTemp, "settings in progress")
	work := filepath.Join(home, "theora-work", "interrupted")
	testdir.Write(t, filepath.Join(work, "work", "draft.txt"), "interrupted Task")
	lines := make(chan string)
	restarted := launchConsole(t, home, profile, "", lines)
	restarted.get("/api/tasks", new([]any))
	if _, err := os.Stat(liveTemp); err != nil {
		t.Fatalf("live writer lost its temporary file: %v", err)
	}
	for _, dir := range []string{worker, box, work, temp} {
		if locked && dir == box {
			continue
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("session folder after restart: %s: %v", dir, err)
		}
	}
	// testdir.SRT checks persistent grants while the test's project still exists.
	if locked {
		var health struct {
			CleanupError string `json:"cleanup_error"`
		}
		restarted.get("/api/health", &health)
		if !strings.Contains(health.CleanupError, filepath.Base(marker)) {
			t.Errorf("missing locked path in console health: %s", health.CleanupError)
		}
		for {
			line := receive(t, lines, nil, "locked file diagnostic")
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
	testdir.Write(t, filepath.Join(repo, "meeting.txt"), "First note.\n"+strings.Repeat("Meeting notes.\n", 80000)+"Final note.\n")
	read, boxed := "cat meeting.txt", `sh -c 'echo "$TMPDIR" > session-temp.txt'`
	if runtime.GOOS == "windows" {
		read, boxed = "type meeting.txt", `cmd /c "echo %TEMP%>session-temp.txt"`
	}
	hostPath := make(chan string, 1)
	model := testdir.ModelServer(t, func(_ *http.Request, q codex.Request) (codex.Response, error) {
		for _, i := range q.Items {
			if _, tail, ok := strings.Cut(i.Output, "head and tail in "); ok {
				path, _, _ := strings.Cut(tail, " ...]")
				data, err := os.ReadFile(path)
				if err != nil || len(data) > 1<<20 || !strings.HasPrefix(string(data), "First note.") || !strings.Contains(string(data[max(0, len(data)-40):]), "Final note.") {
					t.Errorf("overflow log %s: %d bytes: %v", path, len(data), err)
				}
				select {
				case hostPath <- filepath.Dir(path):
				default:
				}
				return testdir.Text("Saved the session paths."), nil
			}
			if i.Kind == "function_call_output" && strings.Contains(i.Output, "error:") {
				return testdir.Text(i.Output), nil
			}
		}
		return testdir.Reply(testdir.Call("shell", "command", read), testdir.Call("shell", "command", boxed)), nil
	})
	c := startConsole(t, home, profile, model)
	c.call("PUT", "/api/conversations/mode", map[string]string{"mode": "auto"}, 200)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := c.createConversation(repo, "Read the meeting notes and record the session temporary folder.")
	waitConsole(t, events, "session commands", func() bool {
		v := c.view(path)
		if v.Pending != nil {
			t.Fatalf("session command: %s", v.Pending.Reason)
		}
		return v.Status == "idle"
	})
	data, err := os.ReadFile(filepath.Join(repo, "session-temp.txt"))
	if err != nil {
		t.Fatal(err)
	}
	box, worker := strings.TrimSpace(string(data)), receive(t, hostPath, events, "host worker output")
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
