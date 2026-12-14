package main_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 99: restarting the console clears the old session's folders and write grants, and reports a locked file while remaining available.
// A console that ends normally clears them itself, and ending its sessions is no cleanup failure.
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
	t.Run("ended console", func(t *testing.T) { t.Parallel(); processEndedSession(t) })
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
	c, _, box, worker := processSessionFolders(t, home, profile, repo, nil)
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
	// Credentials a dead writer or a hand edit of mcp.json left behind go as well; usable logins and a broken entry's stay.
	secrets := filepath.Join(profile, ".theora", "secrets")
	logins := filepath.Join(secrets, "mcp-oauth")
	testdir.Write(t, filepath.Join(secrets, "mcp.json"), `{"servers":{"moved":{"url":"https://a.example/mcp"},"kept":{"url":"https://k.example/mcp"},"broken":{"comand":["uvx"]}}}`)
	testdir.Write(t, filepath.Join(logins, "moved.json"), `{"url":"https://b.example/mcp","token":{"access_token":"moved-token"}}`)
	testdir.Write(t, filepath.Join(logins, "kept.json"), `{"url":"https://k.example/mcp","token":{"access_token":"kept-token"}}`)
	testdir.Write(t, filepath.Join(logins, "broken.json"), `{"url":"https://c.example/mcp"}`)
	secretTemps := []string{filepath.Join(secrets, ".fileio-"+strconv.Itoa(c.pid)+"-1"), filepath.Join(logins, ".fileio-"+strconv.Itoa(c.pid)+"-2")}
	for _, temp := range secretTemps {
		testdir.Write(t, temp, `{"access_token":"half written"}`)
	}
	lines := make(chan string)
	restarted := launchConsole(t, home, profile, "", lines)
	restarted.get("/api/tasks", new([]any))
	for _, kept := range []string{liveTemp, filepath.Join(logins, "kept.json"), filepath.Join(logins, "broken.json")} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("lost after restart: %v", err)
		}
	}
	for _, dir := range append([]string{worker, box, work, temp, filepath.Join(logins, "moved.json")}, secretTemps...) {
		if locked && dir == box {
			continue
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("left after restart: %s: %v", dir, err)
		}
	}
	// testdir checks persistent grants after the consoles exit, before removing the project.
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

func processEndedSession(t *testing.T) {
	home, profile := testdir.Home(t)
	repo := projectRepo(t)
	testdir.SRT(t)
	configureModel(t, home, profile)
	lines := make(chan string, 32)
	c, path, box, worker := processSessionFolders(t, home, profile, repo, lines)
	c.quit()
	var progress bool
	for line := range lines {
		if strings.Contains(line, "저장소 쓰기 권한 회수 중") && strings.Contains(strings.ToLower(line), strings.ToLower(repo)) {
			progress = true
		}
	}
	if runtime.GOOS == "windows" && !progress {
		t.Fatal("missing repository path on shutdown")
	}
	for _, dir := range []string{worker, box} {
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("session folder after the console ended: %s: %v", dir, err)
		}
	}
	restarted := startConsole(t, home, profile, "")
	for _, it := range restarted.view(path).Items {
		if it.Kind == "notice" {
			t.Errorf("notice after the console ended: %s", it.Text)
		}
	}
}

func processSessionFolders(t *testing.T, home, profile, repo string, diagnostics chan<- string) (*testConsole, string, string, string) {
	t.Helper()
	// The host worker publishes a link to long output. The sandbox shell reports
	// its temporary folder. Neither path has to be inferred from the home layout.
	testdir.Write(t, filepath.Join(repo, "meeting.txt"), "First note.\n"+strings.Repeat("Meeting notes.\n", 80000)+"Final note.\n")
	read, boxed := "(cat meeting.txt)", `sh -c 'echo "$TMPDIR" > session-temp.txt'`
	if runtime.GOOS == "windows" {
		read, boxed = "(type meeting.txt)", `cmd /c "echo %TEMP%>session-temp.txt"`
	}
	var hostPath string
	host, sandbox := testdir.Call("shell", "command", read), testdir.Call("shell", "command", boxed)
	provider := make(chatProvider)
	model := testdir.ModelServer(t, provider.chatServe)
	c := launchConsole(t, home, profile, model, diagnostics)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := c.events(ctx, "")
	path := c.createConversationWithMode(repo, "Read the meeting notes and record the session temporary folder.", "auto")
	extra := filepath.Join(testdir.New(t), "created")
	create := testdir.Call("shell", "command", "echo scope > note.txt", "dir", extra)
	receive(t, provider, events, "session command request").reply <- testdir.Reply(create, host, sandbox)
	waitConsole(t, events, "additional scope", func() bool {
		v := c.view(path)
		if v.Pending == nil {
			return false
		}
		if !strings.Contains(v.Pending.Scope, "만들고 쓰기 허락") {
			t.Fatal(v.Pending)
		}
		c.call("POST", path+"/asks/"+v.Pending.ID, map[string]string{"decision": "allow_once"}, 200)
		return true
	})
	result := receive(t, provider, events, "session command results")
	checkScopeFile(t, extra, "note.txt")
	out := testdir.ToolOutput(result.input, host.CallID)
	_, tail, ok := strings.Cut(out, "head and tail in ")
	if !ok {
		t.Fatalf("missing overflow link: %s", out)
	}
	hostPath, _, _ = strings.Cut(tail, " ...]")
	log, err := os.ReadFile(hostPath)
	if err != nil || len(log) > 1<<20 || !strings.HasPrefix(string(log), "First note.") || !strings.Contains(string(log[max(0, len(log)-40):]), "Final note.") {
		t.Fatalf("overflow log %s: %d bytes: %v", hostPath, len(log), err)
	}
	result.reply <- testdir.Text("Saved the session paths.")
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
	box, worker := strings.TrimSpace(string(data)), filepath.Dir(hostPath)
	for _, dir := range []string{box, worker} {
		rel, err := filepath.Rel(home, dir)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			t.Fatalf("unexpected session folder: %q", dir)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Fatal(err)
		}
	}
	return c, path, box, worker
}

// Behavior D8: killing the console leaves an unanswered question and the next console records idle.
func TestSRTProcessRestartQuestion(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	provider := make(chatProvider)
	model := testdir.ModelServer(t, provider.chatServe)
	repo := projectRepo(t)
	s := chatOpen(t, home, profile, repo, testdir.Steps(testdir.Fixed(testdir.Text("Ready.")),
		func(*http.Request, codex.Request) (codex.Response, error) {
			return codex.Response{}, &testdir.HTTPError{Status: 400, Body: "invalid request"}
		}, provider.chatServe))
	failed := s.createConversation(repo, "Rejected request")
	waitConsole(t, s.events, "conversation error", func() bool {
		var v conversation.View
		s.get(failed, &v)
		return v.Status == "error"
	})
	s.modelCall(provider, testdir.Call("ask_human", "questions", cardQuestions()))
	path := s.chatAskPath("ask_human")
	id := filepath.Base(path)
	// Replay after the ask to observe the persisted startup status over HTTP.
	before := s.view(s.path)
	cursor := strconv.FormatInt(before.Items[len(before.Items)-1].ID, 10)
	s.stop()
	c := startConsole(t, home, profile, model)
	events := c.events(t.Context(), cursor)
	for {
		ev := receive(t, events, nil, "startup idle status")
		if ev.Kind == "status" && strings.Contains(ev.Data, `"role":"idle"`) {
			break
		}
	}
	v := c.view(s.path)
	checkRestartActivity(t, before.ActiveAt, v.ActiveAt)
	var rows []conversation.ListEntry
	c.get("/api/conversations", &rows)
	if len(rows) != 2 || rows[0].ID != filepath.Base(failed) || rows[0].Status != "error" || rows[1].Status != "idle" || rows[1].AskID != "" || v.Status != "idle" || v.Pending != nil {
		t.Fatal("restart left an active card")
	}
	askEvent(t, v, "question", id, "")
	for _, it := range v.Items {
		if it.Kind == "question" && bytes.Contains(it.Data, []byte(`"decision"`)) {
			t.Fatal("restart created an answer")
		}
	}
	c.sendMessage(s.path, "Choose again.")
	next := receive(t, provider, events, "resumed turn")
	if !strings.Contains(testdir.ToolOutput(next.input, ""), "error: 하네스가 다시 시작되어 이 호출의 결과를 알 수 없다.") {
		t.Fatal("missing restart tool result")
	}
	next.reply <- testdir.Text("OK.")
}

func checkRestartActivity(t *testing.T, before, after string) {
	t.Helper()
	last, err := time.Parse(time.RFC3339Nano, before)
	if err != nil {
		t.Fatal(err)
	}
	current, err := time.Parse(time.RFC3339Nano, after)
	if err != nil {
		t.Fatal(err)
	}
	if delta := current.Sub(last); delta < 0 || delta > time.Nanosecond {
		t.Fatalf("restart changed active_at from %s to %s (%v)", before, after, delta)
	}
}
