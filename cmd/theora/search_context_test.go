package main_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestChatSearchReference(t *testing.T) {
	t.Parallel()
	repo := projectRepo(t)
	const name = "chapter.txt"
	const before = "north\r\nneedle\r\nneedle\r\nsouth\r\nprivate gap\r\nwest\r\nneedle\r\neast"
	testdir.Write(t, filepath.Join(repo, name), before)
	testdir.Write(t, filepath.Join(repo, "other.txt"), "not matched")
	provider := make(chatProvider)
	s := chatControlled(t, repo, provider)
	s.call("PUT", s.path+"/mode", map[string]string{"mode": "auto"}, 200)
	const word = "Update the north and east lines."
	s.sendMessage(s.path, word)
	find := testdir.Call("search", "pattern", "needle", "glob", "*.txt", "context_lines", 1)
	receive(t, provider, s.events, "find").reply <- testdir.Reply(find)
	next := receive(t, provider, s.events, "search results")
	text := testdir.ToolOutput(next.input, find.CallID)
	shown, ref, _ := strings.Cut(text, "read_id=")
	var id int
	if _, err := fmt.Sscanf(ref, "%d", &id); err != nil || strings.Contains(text, "private gap") || strings.Count(text, "chapter.txt:") != 7 || !strings.Contains(text, "chapter.txt:8-east") {
		t.Fatalf("bad merged search windows: %s", text)
	}
	edit := func(path string, end int) string {
		e := testdir.Call("edit", "path", path, "read_id", id, "patch", []map[string]any{
			{"start_line": 1, "end_line": 1, "new": "North"},
			{"start_line": end, "end_line": end, "new": "East"},
		})
		next.reply <- testdir.Reply(e)
		next = receive(t, provider, s.events, "search-based edit")
		return testdir.ToolOutput(next.input, e.CallID)
	}
	if !strings.HasPrefix(edit("other.txt", 8), "error:") || !strings.HasPrefix(edit(name, 5), "error:") {
		t.Error("accepted an unobserved file or line")
	}
	if got := edit(name, 8); !strings.HasPrefix(got, "ok") {
		t.Errorf("edit: %s", got)
	}
	next.reply <- testdir.Text("Done.")
	steps := toolSteps(s.chatFinish(word))
	s.call("PUT", "/api/settings/console", wire{"language": "ja"}, 200)
	if got := s.toolStep(s.path, steps[0].ID).Output; got == "" || got != shown {
		t.Fatalf("search result after changing language: %q", got)
	}
	got, err := os.ReadFile(filepath.Join(repo, name))
	want := strings.NewReplacer("north", "North", "east", "East").Replace(before)
	if err != nil || string(got) != want {
		t.Fatal("edit corrupted line endings or other lines", string(got), err)
	}
}
