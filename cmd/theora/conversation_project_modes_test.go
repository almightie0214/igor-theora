package main_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestSRTConversationInheritsLatestMode(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) {
		return testdir.Text("Ready."), nil
	})
	c := startConsole(t, home, profile, model)
	events := c.events(t.Context(), "")
	nextMode := func(want string) {
		t.Helper()
		var next struct{ Mode string }
		c.get("/api/conversations/next-mode", &next)
		if next.Mode != want {
			t.Fatalf("next mode = %q, want %q", next.Mode, want)
		}
	}
	open := func(repo, chosen, want string) string {
		t.Helper()
		path := c.createConversationWithMode(repo, "Hello", chosen)
		c.waitReply(events, path, "Ready.")
		if got := c.view(path).Mode; got != want {
			t.Fatalf("%s mode = %q, want %q", path, got, want)
		}
		return path
	}

	nextMode("default")
	firstRepo, otherRepo := projectRepo(t), projectRepo(t)
	first := open(firstRepo, "", "default")
	open(firstRepo, "full", "full")
	c.call("PUT", first+"/mode", map[string]string{"mode": "edit"}, 200)
	nextMode("full")
	last := open(otherRepo, "", "full")
	c.call("PUT", last+"/mode", map[string]string{"mode": "auto"}, 200)
	nextMode("auto")

	c.stop()
	c = startConsole(t, home, profile, model)
	c.call("POST", last+"/archive", nil, 200)
	nextMode("full")
}

func TestConversationRestoresFilesWithoutGit(t *testing.T) {
	home, profile := configuredHome(t)
	base := testdir.New(t)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.ToSlash(base))
	repo := filepath.Join(base, "plain-folder")
	const contract = "Use the project draft."
	const draft, added = "README.md", "Main.java"
	testdir.Write(t, filepath.Join(repo, "AGENTS.md"), contract)
	testdir.Write(t, filepath.Join(repo, draft), "before")

	provider := make(chatProvider)
	c := startConsole(t, home, profile, testdir.ModelServer(t, provider.chatServe))
	var project struct{ Branch string }
	c.get("/api/projects/branch?repo="+url.QueryEscape(repo), &project)
	if project.Branch != "" {
		t.Fatalf("branch for a folder without Git = %q", project.Branch)
	}
	events := c.events(t.Context(), "")
	path := c.createConversationWithMode(repo, "Hello", "full")
	s := &chatSession{testConsole: c, events: events, path: path}
	s.chatFinish("Hello")

	const edit = "Revise this draft and add a second file."
	c.sendMessage(path, edit)
	req := receive(t, provider, events, edit)
	if !testdir.ContainsText(req.input, contract) {
		t.Fatal("local project contract missing from assistant request")
	}
	changes := []codex.Item{
		testdir.Call("edit", "path", draft, "old", "before", "new", "revised"),
		testdir.Call("write", "path", draft, "content", "after"),
		testdir.Call("write", "path", added, "content", "new file"),
	}
	req.reply <- testdir.Reply(changes...)
	result := receive(t, provider, events, "file tool results")
	for _, change := range changes {
		if !slices.ContainsFunc(result.input.Items, func(i codex.Item) bool {
			line, _, _ := strings.Cut(i.Output, "\n")
			return i.Kind == "function_call_output" && i.CallID == change.CallID && line == "ok"
		}) {
			t.Fatalf("%s failed: %s", change.Name, testdir.LastItem(result.input).Output)
		}
	}
	result.reply <- testdir.Text("Draft revised.")
	view := s.chatFinish(edit)
	i := slices.IndexFunc(view.Items, func(i conversation.Item) bool { return i.Kind == "human" && i.Text == edit })
	if i < 0 || !view.Items[i].Restorable || !view.Items[i].FileRestore {
		t.Fatal("missing file restore action for the edit turn")
	}
	check := func(name, want string) {
		t.Helper()
		entries, err := os.ReadDir(repo)
		if err != nil || !slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return entry.Name() == name }) {
			t.Fatalf("directory entry %q missing: %v, %v", name, entries, err)
		}
		data, err := os.ReadFile(filepath.Join(repo, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s = %q, want %q: %v", name, data, want, err)
		}
	}
	check(draft, "after")
	check(added, "new file")
	c.call("POST", fmt.Sprintf("%s/turns/%d/restore", path, view.Items[i].Seq), nil, 200)
	check(draft, "before")
	if _, err := os.Stat(filepath.Join(repo, added)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created file after restore: %v", err)
	}

	const register = "Register the index publication as a Task."
	c.sendMessage(path, register)
	receive(t, provider, events, register).reply <- taskProposal()
	refused := receive(t, provider, events, "Task registration refusal")
	out := testdir.LastItem(refused.input)
	if out.Kind != "function_call_output" || !strings.HasPrefix(out.Output, "error: Git 저장소가 아니어서 Task를 등록할 수 없음") {
		t.Fatalf("Task registration result: %s", out.Output)
	}
	refused.reply <- testdir.Text(out.Output)
	s.chatFinish(register)
	var tasks []json.RawMessage
	c.get("/api/tasks", &tasks)
	if len(tasks) != 0 {
		t.Fatalf("registered %d Tasks in a folder without Git", len(tasks))
	}
}
