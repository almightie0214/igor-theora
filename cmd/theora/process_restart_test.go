package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// The console cleans on normal shutdown, its watcher after a crash, and
// the next console if both died. The address works throughout startup
// cleanup. Shell calls wait, can be stopped, and failures stay visible.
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
		c.waitCleanup()
		c.get("/api/tasks/"+j.id, new(map[string]any))
		if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("finished Task export after restart: %v", err)
		}
	})
	t.Run("watcher lost before ready", processWatcherLoss)
	t.Run("startup during cleanup", processCleanupOverlap)
	t.Run("console exits before ready", processQueuedWatcher)
	t.Run("restart after chat during cleanup", processRestartAfterChat)
	t.Run("stop before first request", processStopPreparing)
	t.Run("unavailable cleanup lock", processBlockedCleanup)
	t.Run("previous session", func(t *testing.T) {
		t.Parallel()
		t.Run("watcher cleans", func(t *testing.T) {
			t.Parallel()
			processRestartSession(t, false)
		})
		t.Run("both stopped, shell during cleanup", processShellDuringCleanup)
	})
	t.Run("ended console", func(t *testing.T) { processEndedSession(t, "quit", "") })
	if runtime.GOOS == "linux" {
		t.Run("SIGTERM", func(t *testing.T) { processEndedSession(t, "term", "") })
	}
	t.Run("window close", func(t *testing.T) { processEndedSession(t, "window", "") })
	if runtime.GOOS == "windows" {
		t.Run("desktop shutdown", func(t *testing.T) { processEndedSession(t, "desktop", "") })
		t.Run("window close during session release", func(t *testing.T) { processEndedSession(t, "window", "session") })
		t.Run("window close during repository release", func(t *testing.T) { processEndedSession(t, "window", "repo") })
		t.Run("locked file", func(t *testing.T) { t.Parallel(); processRestartSession(t, true) })
	}
}

// Hold a real snapshot writer's lock until the next console has served requests.
func blockSweep(t *testing.T, home string) (string, func()) {
	t.Helper()
	project := filepath.Join(home, "projects", "other")
	release := holdTaskLock(t, filepath.Join(project, "objects.lock"))
	left := filepath.Join(project, ".snapshot-interrupted", "index")
	testdir.Write(t, left, "unpublished")
	return left, release
}

func watcherDiagnostic(t *testing.T, c *testConsole, lines <-chan string, want string) string {
	t.Helper()
	for {
		line := receive(t, lines, consoleEvents{activity: c.activity}, want)
		if strings.Contains(line, want) {
			return line
		}
	}
}

func processWatcherLoss(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	old := startConsole(t, home, profile, "")
	old.waitCleanup()
	left, release := blockSweep(t, home)
	defer release()
	old.kill()
	lines := make(chan string, 16)
	next := launchConsole(t, home, profile, "", lines)
	if next.guard == nil {
		t.Fatal("watcher missing")
	}
	if err := next.guard.Kill(); err != nil {
		t.Fatal(err)
	}
	watcherDiagnostic(t, next, lines, "준비 통보 실패")
	var status struct{ Cleaning bool }
	next.get("/api/health", &status)
	if !status.Cleaning {
		t.Fatal("lost cleanup order")
	}
	release()
	old.stop()
	next.waitCleanup()
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Fatal("snapshot left after watcher loss", err)
	}
}

// Kill the console that wrote the conversation while its predecessor
// was cleaning. A successful third startup must not mask a failed watcher.
func processRestartAfterChat(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	model := testdir.ModelServer(t, testdir.Turns(testdir.Text("Ready."), testdir.Text("Saved.")))
	first := startConsole(t, home, profile, model)
	first.waitCleanup()
	_, release := blockSweep(t, home)
	defer release()
	first.kill()

	secondLog := make(chan string, 32)
	second := launchConsole(t, home, profile, model, secondLog)
	events := second.events(t.Context(), "")
	path := second.createConversation(repo, "Read the notes.")
	second.waitReply(events, path, "Ready.")
	second.sendMessage(path, "Save the answer.")
	second.waitReply(events, path, "Saved.")
	release()
	first.stop()
	second.waitCleanup()

	left, unlock := blockSweep(t, home)
	defer unlock()
	second.kill()
	thirdLog := make(chan string, 32)
	third := launchConsole(t, home, profile, model, thirdLog)
	unlock()
	second.stop()
	third.waitCleanup()
	view := third.view(path)
	if !slices.ContainsFunc(view.Items, func(i conversation.Item) bool { return i.Kind == "assistant" && i.Text == "Saved." }) {
		t.Fatal("lost the last answer")
	}
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Fatal("unfinished cleanup", err)
	}
	third.quit()
	checkCleanupLog(t, secondLog)
	checkCleanupLog(t, thirdLog)
}

func checkCleanupLog(t *testing.T, lines <-chan string) {
	t.Helper()
	for line := range lines {
		if strings.Contains(line, "정리 실패") || strings.Contains(line, "정리 프로세스 사용 불가") {
			t.Error(line)
		}
	}
}

func processCleanupOverlap(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	old, _, box, worker := processSessionFolders(t, home, profile, repo, nil)
	left, release := blockSweep(t, home)
	defer release()
	old.kill()
	// The cleanup process is still alive, but has no copy of the listener.
	port, err := net.Listen("tcp", strings.TrimPrefix(old.base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer port.Close()
	provider := make(chatProvider)
	next := startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
	var status struct {
		Cleaning bool
		Error    string `json:"cleanup_error"`
	}
	next.get("/api/health", &status)
	if !status.Cleaning {
		t.Fatal("new console skipped cleanup")
	}
	if _, err := os.Stat(left); err != nil {
		t.Fatal(err)
	}
	events := next.events(t.Context(), "")
	checkSettingsDuringCleanup(t, next)
	path := next.createConversationWithMode(repo, "Wait for the sandbox.", "auto")
	receive(t, provider, events, "unblocked model").reply <- testdir.CallReply("shell", "command", "echo canceled > canceled.txt")
	waitConsole(t, events, "blocked launch", func() bool { return next.view(path).SandboxPending })
	next.call("POST", path+"/interrupt", nil, 200)
	waitConsole(t, events, "interrupt before cleanup", func() bool {
		v := next.view(path)
		return v.Status == "idle" && !v.SandboxPending
	})
	next.sendMessage(path, "Just reply.")
	receive(t, provider, events, "reply during previous cleanup").reply <- testdir.Text("OK.")
	waitConsole(t, events, "model-only turn", func() bool { return next.view(path).Status == "idle" })
	data := next.call("POST", path+"/archive", nil, 409)
	if !strings.Contains(string(data), "샌드박스 정리 중입니다. 잠시 뒤에 다시 시도하세요.") {
		t.Fatalf("archive during cleanup: %s", data)
	}
	release()
	old.stop()
	next.waitCleanup()
	next.get("/api/health", &status)
	if status.Error != "" {
		t.Fatal(status.Error)
	}
	checkSessionCleanup(t, home, repo, worker, box)
	if _, err := os.Stat(filepath.Join(repo, "canceled.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("interrupted command ran", err)
	}
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("snapshot left after cleanup", err)
	}
}

// Both consoles exit while the first cleanup is blocked.
func processQueuedWatcher(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	first := startConsole(t, home, profile, "")
	first.waitCleanup()
	left, release := blockSweep(t, home)
	defer release()
	first.kill()
	queued := startConsole(t, home, profile, "")
	var status struct{ Cleaning bool }
	queued.get("/api/health", &status)
	if !status.Cleaning || queued.guard == nil || first.guard == nil {
		t.Fatal("missing queued watcher")
	}
	queued.kill()
	// Only the second watcher can remove the file once the lock is released.
	if err := first.guard.Kill(); err != nil {
		t.Fatal(err)
	}
	first.stop()
	if _, err := os.Stat(left); err != nil {
		t.Fatal(err)
	}
	release()
	queued.stop()
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Fatal("queued watcher left snapshot", err)
	}
}

func checkSettingsDuringCleanup(t *testing.T, c *testConsole) {
	t.Helper()
	for _, req := range []struct{ method, path string }{
		{"PUT", "/api/mcp/test-server"}, {"DELETE", "/api/mcp/test-server"}, {"POST", "/api/mcp/test-server/login"}, {"POST", "/api/skills"}, {"POST", "/api/mcp/test"},
	} {
		data := c.call(req.method, req.path, map[string]any{"command": []string{"node"}}, 409)
		if !strings.Contains(string(data), "샌드박스 정리 중입니다. 잠시 뒤에 다시 시도하세요.") {
			t.Fatalf("%s: %s", req.path, data)
		}
	}
}

func processStopPreparing(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	testdir.Write(t, filepath.Join(home, "plugins", "start", "hooks", "hooks.json"), `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo ready"}]}]}}`)
	turnOnPlugins(t, home, "start")
	_, release := blockSweep(t, home)
	defer release()
	provider := make(chatProvider)
	c := startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
	events := c.events(t.Context(), "")
	const first, second = "Remember the title.", "Now answer."
	path := c.createConversationWithMode(repo, first, "auto")
	waitConsole(t, events, "startup hook waiting for cleanup", func() bool {
		v := c.view(path)
		return v.Status == "preparing" && v.SandboxPending
	})
	c.call("POST", path+"/interrupt", nil, 200)
	waitConsole(t, events, "stopped preparation", func() bool {
		v := c.view(path)
		return v.Status == "idle" && !v.SandboxPending && len(v.Waiting) == 1 && v.Waiting[0].Body == first
	})
	release()
	c.sendMessage(path, second)
	q := receive(t, provider, events, "both messages after resuming")
	if !testdir.HasMessage(q.input, "user", first) || !testdir.HasMessage(q.input, "user", second) {
		t.Fatal("missing message after resuming", q.input.Items)
	}
	q.reply <- testdir.Text("Both received.")
	(&chatSession{testConsole: c, path: path, events: events}).chatFinish(second)
}

func processBlockedCleanup(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	lock := filepath.Join(home, "data", "cleanup.lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	provider := make(chatProvider)
	c := startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
	c.waitCleanup()
	var health struct {
		OK    bool
		Error string `json:"cleanup_error"`
	}
	c.get("/api/health", &health)
	if !health.OK || !strings.Contains(health.Error, lock) {
		t.Fatal(health)
	}
	events := c.events(t.Context(), "")
	repo := projectRepo(t)
	id := registerTask(t, home, profile, repo, "Edition note", "The note is ready")
	data := c.call("POST", "/api/tasks/"+id+"/archive", nil, 500)
	var failure struct{ Error string }
	if err := json.Unmarshal(data, &failure); err != nil || failure.Error != health.Error {
		t.Fatalf("archive after cleanup lock failure: %s, want %s", data, health.Error)
	}
	path := c.createConversationWithMode(repo, "Run the command", "auto")
	receive(t, provider, events, "shell request").reply <- testdir.CallReply("shell", "command", "echo unexpected > unexpected.txt")
	q := receive(t, provider, events, "lock error")
	if out := testdir.ToolOutput(q.input, ""); !strings.Contains(out, "샌드박스 정리 잠금 실패") || !strings.Contains(out, lock) {
		t.Fatal(out)
	}
	q.reply <- testdir.Text("Blocked.")
	(&chatSession{testConsole: c, path: path, events: events}).chatFinish("Run the command")
	if _, err := os.Stat(filepath.Join(repo, "unexpected.txt")); !os.IsNotExist(err) {
		t.Fatal("command ran", err)
	}
}

func leaveInterruptedSession(t *testing.T, home, profile string) (string, []string, []string) {
	t.Helper()
	oldRepo := projectRepo(t)
	lines := make(chan string, 32)
	old, _, box, worker := processSessionFolders(t, home, profile, oldRepo, lines)
	// The outer Windows test job denies breakaway. The watcher must
	// still run in that job until explicitly killed.
	if runtime.GOOS == "windows" {
		line := watcherDiagnostic(t, old, lines, "작업 개체 전체")
		if !strings.Contains(line, "분리하지 못했습니다") || !strings.Contains(line, "다음에 켤 때 정리합니다") {
			t.Fatal(line)
		}
	}
	if old.guard == nil {
		t.Fatal("no watcher after startup")
	}
	if err := old.guard.Kill(); err != nil {
		t.Fatal(err)
	}
	watcherDiagnostic(t, old, lines, "정리 프로세스 사용 불가")
	var health struct {
		OK    bool
		Error string `json:"cleanup_error"`
	}
	old.get("/api/health", &health)
	if !health.OK || health.Error != "" {
		t.Fatalf("console after watcher exit: %+v", health)
	}
	old.stop()
	records, err := filepath.Glob(filepath.Join(home, "data", "sandbox-records", "*.json"))
	if err != nil || len(records) == 0 {
		t.Fatal("no interrupted records", err)
	}
	roots := openBoxes(t, home, profile)
	if _, err := os.Stat(box); err != nil {
		t.Fatal(err)
	}
	testdir.CheckKeptRepo(t, oldRepo)
	return oldRepo, roots, append(records, box, worker)
}

func processShellDuringCleanup(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	oldRepo, roots, oldFiles := leaveInterruptedSession(t, home, profile)
	// The next command uses a different repository and fresh records.
	repo := projectRepo(t)
	left, release := blockSweep(t, home)
	defer release()
	provider := make(chatProvider)
	c := startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
	events := c.events(t.Context(), "")
	var status struct{ Cleaning bool }
	c.get("/api/health", &status)
	if !status.Cleaning {
		t.Fatal("missing cleanup at published address")
	}
	path := c.createConversationWithMode(repo, "Save the result.", "auto")
	command := testdir.Call("shell", "command", "echo ready > ready.txt")
	receive(t, provider, events, "shell request").reply <- testdir.Reply(command)
	waitConsole(t, events, "sandbox pending", func() bool { return c.view(path).SandboxPending })
	var rows []conversation.ListEntry
	c.get("/api/conversations", &rows)
	if !slices.ContainsFunc(rows, func(row conversation.ListEntry) bool {
		return row.ID == filepath.Base(path) && row.SandboxPending && row.Status == "working"
	}) {
		t.Fatal(rows)
	}
	if _, err := os.Stat(filepath.Join(repo, "ready.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("early command", err)
	}
	release()
	for status.Cleaning {
		event, ok, err := waitProcessEvent(c.activity, events.stream, 30*time.Second)
		if !ok || err != nil {
			t.Fatal("cleanup notification", err)
		}
		if event.Kind == "settings" {
			c.get("/api/health", &status)
		}
	}
	for _, path := range slices.Concat(roots, oldFiles, []string{left}) {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("left after startup: %s: %v", path, err)
		}
	}
	testdir.CheckGrants(t, append(roots, oldRepo))
	result := receive(t, provider, events, "shell output")
	if out := testdir.ToolOutput(result.input, command.CallID); !strings.Contains(out, "exit_code=0") {
		t.Fatal(out)
	}
	if data, err := os.ReadFile(filepath.Join(repo, "ready.txt")); err != nil || strings.TrimSpace(string(data)) != "ready" || c.view(path).SandboxPending {
		t.Fatal(string(data), err)
	}
	result.reply <- testdir.Text("Ready.")
}

func processRestartSession(t *testing.T, locked bool) {
	t.Helper()
	testdir.SRT(t)
	home, profile := testdir.Home(t)
	repo := projectRepo(t)
	configureModel(t, home, profile)
	c, _, box, worker := processSessionFolders(t, home, profile, repo, nil)
	marker := filepath.Join(box, "unfinished-note.txt")
	var unlock func()
	if locked {
		file, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			t.Fatal(err)
		}
		unlock = sync.OnceFunc(func() {
			if err := file.Close(); err != nil {
				t.Error(err)
			}
		})
		t.Cleanup(func() {
			unlock()
			if err := processForgetLockedGrants(home, repo); err != nil {
				t.Error(err)
			}
		})
	}
	c.stop()
	if !locked {
		checkSessionCleanup(t, home, repo, worker, box)
	}
	temp := filepath.Join(home, "config", ".fileio-"+strconv.Itoa(c.process.Pid)+"-12345")
	testdir.Write(t, temp, "unfinished settings")
	reportTemp := filepath.Join(home, "data", filepath.Base(temp))
	testdir.Write(t, reportTemp, "unfinished cleanup diagnostic")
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
	secretTemps := []string{filepath.Join(secrets, ".fileio-"+strconv.Itoa(c.process.Pid)+"-1"), filepath.Join(logins, ".fileio-"+strconv.Itoa(c.process.Pid)+"-2")}
	for _, temp := range secretTemps {
		testdir.Write(t, temp, `{"access_token":"half written"}`)
	}
	lines := make(chan string, 32)
	restarted := launchConsole(t, home, profile, "", lines)
	restarted.waitCleanup()
	restarted.get("/api/tasks", new([]any))
	for _, kept := range []string{liveTemp, filepath.Join(logins, "kept.json"), filepath.Join(logins, "broken.json")} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("lost after restart: %v", err)
		}
	}
	for _, dir := range append([]string{worker, box, work, temp, reportTemp, filepath.Join(logins, "moved.json")}, secretTemps...) {
		// A failed private temp release keeps the whole worker for retry.
		if locked && (dir == box || dir == worker) {
			continue
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("left after restart: %s: %v", dir, err)
		}
	}
	// testdir checks persistent grants after the consoles exit, before removing the project.
	if locked {
		checkLockedCleanup(t, restarted, lines, marker)
		unlock()
		restarted.quit()
		retry := startConsole(t, home, profile, "")
		retry.waitCleanup()
		checkSessionCleanup(t, home, repo, worker, box)
	}
}

func checkLockedCleanup(t *testing.T, restarted *testConsole, lines <-chan string, marker string) {
	t.Helper()
	var health struct {
		CleanupError string `json:"cleanup_error"`
	}
	restarted.get("/api/health", &health)
	if !strings.Contains(health.CleanupError, filepath.Base(marker)) {
		t.Errorf("missing locked path in console health: %s", health.CleanupError)
	}
	for _, phase := range []string{"이전 콘솔 종료 후 정리 실패", "지난 세션 정리 실패"} {
		for {
			line := receive(t, lines, consoleEvents{activity: restarted.activity}, "locked file diagnostic")
			if strings.Contains(line, filepath.Base(marker)) && strings.Contains(line, phase) {
				break
			}
		}
	}
}

func checkSessionCleanup(t *testing.T, home, repo, worker, box string) {
	t.Helper()
	for _, dir := range []string{worker, box} {
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("session folder after shutdown: %s: %v", dir, err)
		}
	}
	records, err := os.ReadDir(filepath.Join(home, "data", "sandbox-records"))
	if err != nil || len(records) != 0 {
		t.Fatalf("sandbox records after shutdown: %v: %v", records, err)
	}
	testdir.CheckGrants(t, []string{repo, home, box, worker})
}

// The console launches this stand-in in its usual job. Once signalled,
// it must still be alive to forward the request to the installed helper.
func runPermissionHelper() {
	repo := os.Getenv("THEORA_TEST_REPO")
	if os.Args[1] == "acl" && os.Args[2] == "forget" && (repo == "" || targetsRepo(repo, os.Args[3:])) {
		resp, err := http.Get(os.Getenv("THEORA_TEST_RELEASE"))
		if err != nil {
			panic(err)
		}
		resp.Body.Close()
	}
	cmd := exec.Command(os.Getenv("THEORA_TEST_SRT_WIN"), os.Args[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Compare directory identities across drive, UNC and extended path spellings.
func targetsRepo(repo string, args []string) bool {
	want, err := os.Stat(repo)
	if err != nil {
		panic(err)
	}
	for _, arg := range args {
		if filepath.IsAbs(arg) {
			if info, err := os.Stat(filepath.Clean(arg)); err == nil && os.SameFile(want, info) {
				return true
			}
		}
	}
	return false
}

// Let the real sandbox start before interposing on the console's direct
// permission commands. Hold the selected forget until the console closes HTTP.
func holdForget(t *testing.T, repo string) ([]string, func(*testConsole, string)) {
	shim, err := exec.LookPath("theora-srt.cmd")
	if err != nil {
		t.Fatal(err)
	}
	bin := testdir.New(t)
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	helper := filepath.Join("node_modules", "@almightie0214", "sandbox-runtime", "vendor", "srt-win", arch, "srt-win.exe")
	entered, resume := make(chan error, 1), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	var first sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first.Do(func() { entered <- nil })
		<-resume
	}))
	t.Cleanup(server.Close)
	env := []string{
		"THEORA_TEST_REPO=" + repo,
		"PATH=" + bin + ";" + os.Getenv("PATH"),
		"THEORA_TEST_RELEASE=" + server.URL,
		"THEORA_TEST_SRT_WIN=" + filepath.Join(filepath.Dir(shim), helper),
	}
	return env, func(c *testConsole, path string) {
		t.Cleanup(release)
		exe := filepath.Join(bin, helper)
		if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
			t.Fatal(err)
		}
		if err := copyExecutable(os.Args[0], exe); err != nil {
			t.Fatal(err)
		}
		testdir.Write(t, filepath.Join(bin, "theora-srt.cmd"), "@exit /b 1")
		req, err := http.NewRequestWithContext(t.Context(), "PUT", c.base+path+"/mode", strings.NewReader(`{"mode":"full"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", c.base)
		req.Header.Set("Content-Type", "application/json")
		go func() {
			resp, err := c.client.Do(req)
			if err == nil {
				defer resp.Body.Close()
			}
			first.Do(func() {
				if err == nil {
					entered <- fmt.Errorf("mode change ended before acl forget: %s", responseDetail(resp))
					return
				}
				entered <- fmt.Errorf("mode change ended before acl forget: %w", err)
			})
			release()
		}()
		if startErr, _, idle := waitProcessEvent(c.activity, entered, 30*time.Second); idle != nil {
			t.Fatal(idle)
		} else if startErr != nil {
			t.Fatal(startErr)
		}
	}
}

func processEndedSession(t *testing.T, how, hold string) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := testdir.Home(t)
	repo := projectRepo(t)
	configureModel(t, home, profile)
	var lines chan string
	if how == "quit" && runtime.GOOS == "windows" {
		lines = make(chan string, 32)
	}
	var env []string
	var duringRelease func(*testConsole, string)
	switch hold {
	case "session":
		env, duringRelease = holdForget(t, "")
	case "repo":
		env, duringRelease = holdForget(t, repo)
	}
	c, path, box, worker := processSessionFolders(t, home, profile, repo, lines, env...)
	testdir.CheckKeptRepo(t, repo)
	if how == "desktop" {
		checkDesktopRelease(t, c)
	} else if how == "quit" {
		c.quit()
	} else {
		if duringRelease != nil {
			duringRelease(c, path)
		}
		c.closeSignal(how == "term")
	}
	if lines != nil {
		checkReleaseProgress(t, lines, repo)
	}
	// Check before a new console can finish any missed work.
	checkSessionCleanup(t, home, repo, worker, box)
	// Quit normally after restart so stderr is drained before checking it.
	restartLog := make(chan string, 32)
	restarted := launchConsole(t, home, profile, testdir.ModelServer(t, testdir.Turns()), restartLog)
	restarted.waitCleanup()
	var health struct {
		CleanupError string `json:"cleanup_error"`
	}
	restarted.get("/api/health", &health)
	if health.CleanupError != "" {
		t.Error(health.CleanupError)
	}
	for _, it := range restarted.view(path).Items {
		if it.Kind == "notice" {
			t.Errorf("notice after the console ended: %s", it.Text)
		}
	}
	restarted.quit()
	checkCleanupLog(t, restartLog)
}

func checkReleaseProgress(t *testing.T, lines <-chan string, repo string) {
	t.Helper()
	var progress bool
	for line := range lines {
		if strings.Contains(line, "저장소 쓰기 권한 회수 중") && strings.Contains(strings.ToLower(line), strings.ToLower(repo)) {
			progress = true
		}
	}
	if !progress {
		t.Fatal("missing repository path on shutdown")
	}
}

func processSessionFolders(t *testing.T, home, profile, repo string, diagnostics chan<- string, env ...string) (*testConsole, string, string, string) {
	t.Helper()
	// The host worker publishes a link to long output. The sandbox shell reports
	// its temporary folder. Neither path has to be inferred from the home layout.
	testdir.Write(t, filepath.Join(repo, "meeting.txt"), "First note.\n"+strings.Repeat("Meeting notes.\n", 80000)+"Final note.\n")
	read := "(cat meeting.txt)"
	boxed := `node -e "require('node:fs').writeFileSync('session-temp.txt',require('node:os').tmpdir())"`
	var hostPath string
	host, sandbox := testdir.Call("shell", "command", read), testdir.Call("shell", "command", boxed)
	provider := make(chatProvider)
	model := testdir.ModelServer(t, provider.chatServe)
	c := launchConsole(t, home, profile, model, diagnostics, env...)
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
	paths := session.OutputPaths(out)
	if len(paths) != 1 {
		t.Fatalf("missing overflow link: %s", out)
	}
	hostPath = paths[0]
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
		rel, err := filepath.Rel(boxParent(t, home, profile), dir)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			t.Fatalf("unexpected session folder: %q", dir)
		}
		if _, err := os.Stat(dir); err != nil {
			t.Fatal(err)
		}
	}
	return c, path, box, worker
}

// Behavior D8: a console that ends breaks an unanswered question off. The next one shows why, and trying again goes on.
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
	s.alone()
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
	// What broke off comes back to the list also when the person had put it off until an answer that will not come now.
	s.call("PUT", s.path+"/snooze", map[string]any{"until": "answer"}, 200)
	s.stop()
	c := startConsole(t, home, profile, model)
	events := c.events(t.Context(), cursor)
	for {
		ev := events.next(t, "startup error status")
		if ev.Kind == "status" && strings.Contains(ev.Data, `"role":"error"`) {
			break
		}
	}
	var v conversation.View
	c.get(s.path, &v)
	checkRestartActivity(t, before.ActiveAt, v.ActiveAt)
	var rows []conversation.ListEntry
	c.get("/api/conversations", &rows)
	if len(rows) != 2 || v.Status != "error" || v.Pending != nil || string(v.Failure) != `{"kind":"console"}` {
		t.Fatalf("restart left an active card or no reason: %s %s", v.Status, v.Failure)
	}
	for _, row := range rows {
		if row.Attention.State != "wait" || row.Attention.Kind != "error" {
			t.Fatalf("list: %+v", row.Attention)
		}
	}
	askEvent(t, v, "question", id, "")
	for _, it := range v.Items {
		if it.Kind == "question" && bytes.Contains(it.Data, []byte(`"decision"`)) {
			t.Fatal("restart created an answer")
		}
	}
	c.call("POST", s.path+"/retry", nil, 200)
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
