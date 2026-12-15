package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior: a foreground command that leaves a child holding its output ends with its own
// exit code. The result says that later output was not received; it is not an error.
func TestConversationShellLeavesChild(t *testing.T) {
	t.Parallel()
	c := actionConsole(t, testdir.Fixed(riskScores(0.1, 0.1, 0.1)))
	c.mode = "full"
	c.sandboxOpen()
	const word = "Start a child"
	c.sandboxSend(word, testdir.CallReply("shell", "command", "sleep 5 &"))
	if out := c.sandboxResult(word); !strings.Contains(out, "exit_code=0") || strings.Contains(out, "error:") || !strings.Contains(out, "출력을 쥔 자식 프로세스") {
		t.Fatal(out)
	}
	var call struct {
		Summary string
		Exit    *int `json:"exit_code"`
	}
	items := c.view(c.path).Items
	asked := slices.IndexFunc(items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == word })
	tools := slices.IndexFunc(items[asked+1:], func(i conversation.Item) bool { return i.Kind == "tools" })
	if tools < 0 {
		t.Fatalf("no tool row: %+v", items)
	}
	if err := json.Unmarshal(items[asked+1+tools].Calls[0], &call); err != nil || call.Exit == nil || *call.Exit != 0 || strings.Contains(call.Summary, "error:") {
		t.Fatalf("recorded command: %+v %v", call, err)
	}
}

// Behavior: in a folder without Git, a write whose target cannot be read for its backup still
// runs. The turn drops the file backups it already saved, says once that it cannot be restored,
// and offers no restore.
func TestConversationWriteWithoutFileBackup(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Fatal("root can read a write-only file, so this test cannot make the previous contents unreadable; run it as another user")
	}
	home, profile := configuredHome(t)
	base := testdir.New(t)
	ceiling := "GIT_CEILING_DIRECTORIES=" + base + string(os.PathListSeparator) + filepath.Dir(home)
	repo := filepath.Join(base, "plain-folder")
	kept, locked := filepath.Join(repo, "kept.txt"), filepath.Join(repo, "locked.txt")
	testdir.Write(t, kept, "kept before")
	testdir.Write(t, locked, "locked before")
	if err := os.Chmod(locked, 0200); err != nil {
		t.Fatal(err)
	}
	provider := make(chatProvider)
	console := startConsole(t, home, profile, testdir.ModelServer(t, testdir.ByModel(map[string]testdir.Answer{"chat": provider.chatServe})), ceiling)
	c := &sandboxChat{testConsole: console, home: home, profile: profile, repo: repo, mode: "full", eventsCh: console.events(t.Context(), ""), provider: provider}
	c.sandboxOpen()
	const word, lost = "Update both files", "이 턴은 되돌릴 수 없음 · 턴 백업 실패: "
	c.sendMessage(c.path, word)
	req := receive(t, c.provider, c.eventsCh, word)
	writes := []codex.Item{testdir.Call("write", "path", "kept.txt", "content", "kept after"), testdir.Call("write", "path", "locked.txt", "content", "locked after")}
	req.reply <- testdir.Reply(writes...)
	req = receive(t, c.provider, c.eventsCh, "write results")
	for _, w := range writes {
		if out := testdir.ToolOutput(req.input, w.CallID); out != "ok" && !strings.HasPrefix(out, "ok\n") {
			t.Fatalf("write %s: %s", w.Arguments, out)
		}
	}
	if n := countText(req.input.Items, lost); n != 1 {
		t.Fatalf("model saw the lost turn %d times: %+v", n, req.input.Items)
	}
	req.reply <- testdir.Text("Both updated.")
	s := chatSession{testConsole: c.testConsole, events: c.eventsCh, path: c.path}
	v := s.chatFinish(word)
	notices := slices.DeleteFunc(slices.Clone(v.Items), func(i conversation.Item) bool { return i.Kind != "notice" || !strings.HasPrefix(i.Text, lost) })
	if len(notices) != 1 || !strings.Contains(notices[0].Text, "locked.txt") {
		t.Fatalf("lost turn notices: %+v", notices)
	}
	if slices.ContainsFunc(v.Items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == word && i.Restorable }) {
		t.Fatal("a turn without backup offers to restore")
	}
	records, err := filepath.Glob(filepath.Join(home, "projects", "*", "conversations", filepath.Base(c.path), "turns.git", "turns", "*"))
	if err != nil || len(records) != 0 {
		t.Fatalf("file backups after the failed turn: %v %v", records, err)
	}
	checkWritten(t, locked, map[string]string{kept: "kept after", locked: "locked after"})
}

// checkWritten makes the write-only file readable again and compares contents.
func checkWritten(t *testing.T, locked string, want map[string]string) {
	t.Helper()
	if err := os.Chmod(locked, 0600); err != nil {
		t.Fatal(err)
	}
	for path, contents := range want {
		if data, err := os.ReadFile(path); err != nil || string(data) != contents {
			t.Fatalf("%s = %q, want %q: %v", path, data, contents, err)
		}
	}
}

// A failed revoke or removal leaves its record for the next launch, even
// when other sessions are still using their own records.
func TestSRTRetrySandboxCleanup(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	past := filepath.Join(home, "projects", "old", "conversations", "C-previous")
	for _, name := range []string{"readers", "workers"} {
		testdir.Write(t, filepath.Join(past, name, "old"), "old")
	}
	protectParent(t, past)
	stale := filepath.Join(home, "theora-work", "abandoned")
	testdir.Write(t, filepath.Join(stale, "note"), "leftover")
	protectParent(t, filepath.Dir(stale))
	provider := make(chatProvider)
	api := startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
	c := &sandboxChat{testConsole: api, home: home, profile: profile, repo: projectRepo(t), mode: "auto", eventsCh: api.events(t.Context(), ""), provider: provider}
	c.sandboxOpen()
	c.sandboxSend("Open", testdir.Reply(testdir.Call("read", "path", "CLAUDE.md"), testdir.Call("shell", "command", "echo first")))
	if got := c.sandboxResult("Open"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	dir := filepath.Join(c.home, "data", "sandbox-records")
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chmod(dir, 0700); err != nil {
			t.Error(err)
		}
	}()
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "full"}, 200)
	var health struct {
		Error string `json:"cleanup_error"`
	}
	c.get("/api/health", &health)
	for _, name := range []string{dir, stale, filepath.Join(past, "workers"), filepath.Join(past, "readers")} {
		if !strings.Contains(health.Error, name) {
			t.Fatalf("missing %s in cleanup diagnostic: %s", name, health.Error)
		}
	}
	if err := os.Chmod(past, 0700); err != nil {
		t.Fatal(err)
	}
	current, err := filepath.Glob(filepath.Join(home, "projects", "*", "conversations", "*", "workers", "*"))
	if err != nil || len(current) != 1 {
		t.Fatalf("live worker: %v %v", current, err)
	}
	live := filepath.Join(current[0], "new-session")
	testdir.Write(t, live, "live")
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(stale), 0700); err != nil {
		t.Fatal(err)
	}
	c.call("PUT", c.path+"/mode", map[string]string{"mode": "auto"}, 200)
	c.sandboxSend("Reopen", testdir.CallReply("shell", "command", "echo second"))
	if got := c.sandboxResult("Reopen"); !strings.Contains(got, "exit_code=0") {
		t.Fatal(got)
	}
	health.Error = ""
	c.get("/api/health", &health)
	if health.Error != "" {
		t.Fatal(health.Error)
	}
	checkPreviousFolders(t, past, live, stale)
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("cleanup retry: %v %v", entries, err)
	}
}

func protectParent(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(path, 0700); err != nil && !os.IsNotExist(err) {
			t.Error(err)
		}
	})
}
func checkPreviousFolders(t *testing.T, past, live, stale string) {
	t.Helper()
	for _, path := range []string{stale, filepath.Join(past, "workers"), filepath.Join(past, "readers")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("previous workspace %s still present: %v", path, err)
		}
	}
	if b, err := os.ReadFile(live); err != nil || string(b) != "live" {
		t.Fatalf("new path removed: %v", err)
	}
}
