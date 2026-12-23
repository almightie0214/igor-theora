package main_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func (c *testConsole) drafts(path string) (d store.Drafts) {
	c.t.Helper()
	c.get(path+"/drafts", &d)
	return d
}

func keptFiles(t *testing.T, dir string, want int) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != want {
		t.Fatalf("%s holds %d files, want %d: %v", dir, len(files), want, err)
	}
}

// Words not sent yet, with their files, outlive the console, for the next new conversation and for one that exists.
// Sending or dropping them removes the files, and a new start removes files no words have.
// Another screen that still shows sent words cannot harm them.
func TestChatDrafts(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) { return testdir.Text("Noted."), nil })
	c := startConsole(t, home, profile, model)
	c.waitCleanup()
	const note = "Water the basil at dawn.\n"
	files := c.attach("/api", codex.File{Name: "note.txt", Data: []byte(note)}, codex.File{Name: "left.txt", Data: []byte("not saved")})
	c.call("PUT", "/api/drafts", map[string]any{"input": map[string]any{"text": "Plan the garden", "files": files[:1]}}, 200)
	c.stop()
	c = startConsole(t, home, profile, model)
	c.waitCleanup()
	fresh := filepath.Join(home, "data", "drafts")
	keptFiles(t, fresh, 1)
	left := c.drafts("/api").Input
	if left.Text != "Plan the garden" || len(left.Files) != 1 || string(c.call("GET", "/api/drafts/files/"+left.Files[0].Stored, nil, 200)) != note {
		t.Fatalf("after the restart: %+v", left)
	}
	events := c.events(t.Context(), "")
	c.listChatModels("openai")
	var created store.Conversation
	if err := json.Unmarshal(c.call("POST", "/api/conversations", map[string]any{"model": modelTarget("openai", "chat"), "repo": repo, "text": left.Text, "files": left.Files}, 200), &created); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + created.ID
	c.waitReply(events, path, "Noted.")
	first := c.view(path).Items[0]
	if len(first.Files) != 1 || string(c.call("GET", first.Files[0].URL, nil, 200)) != note || c.drafts("/api").Input.Text != "" {
		t.Fatalf("sent words %+v, left %+v", first, c.drafts("/api"))
	}
	keptFiles(t, fresh, 0)
	checkConversationDrafts(t, c, events, path, oneArchivePath(t, home, "projects", "*", "conversations", created.ID))
}

func checkConversationDrafts(t *testing.T, c *testConsole, events consoleEvents, path, folder string) {
	t.Helper()
	folder = filepath.Join(folder, "drafts")
	marked := func() bool {
		t.Helper()
		var list []store.Conversation
		c.get("/api/conversations", &list)
		if len(list) != 1 {
			t.Fatalf("conversations: %+v", list)
		}
		return list[0].Draft
	}
	files := c.attach(path, codex.File{Name: "a.txt", Data: []byte("a")}, codex.File{Name: "b.txt", Data: []byte("b")})
	c.call("PUT", path+"/drafts", map[string]any{"input": map[string]any{"text": "And the roses?", "files": files[:1]}, "stash": map[string]any{"text": "Later", "files": files[1:]}}, 200)
	for events.next(t, "the list event").Kind != "list" {
	}
	if d := c.drafts(path); !marked() || d.Input.Text != "And the roses?" || len(d.Stash) != 1 || d.Stash[0].Files[0].Name != "b.txt" {
		t.Fatalf("words left in the conversation: %+v, marked %v", d, marked())
	}
	c.call("POST", path+"/messages", map[string]any{"text": "And the roses?", "files": files[:1]}, 200)
	c.waitReply(events, path, "Noted.")
	keptFiles(t, folder, 1)
	d := c.drafts(path)
	if marked() || d.Input.Text != "" || len(d.Stash) != 1 {
		t.Fatalf("after sending: %+v, marked %v", d, marked())
	}
	again := map[string]any{"text": "And the roses, please?", "files": files[:1]}
	c.call("POST", path+"/messages", again, 400)
	items := c.view(path).Items
	at := slices.IndexFunc(items, func(it conversation.Item) bool { return it.Text == "And the roses?" })
	if at < 0 || string(c.call("GET", items[at].Files[0].URL, nil, 200)) != "a" {
		t.Fatalf("the sent words after another screen sent their file again: %+v", items)
	}
	c.call("PUT", path+"/drafts", map[string]any{"input": again}, 200)
	if d := c.drafts(path).Input; d.Text != again["text"] || len(d.Files) != 0 {
		t.Fatalf("words saved with a file that is gone: %+v", d)
	}
	c.call("PUT", path+"/drafts", map[string]any{"drop": d.Stash[0].ID, "input": map[string]string{"text": ""}}, 200)
	if d := c.drafts(path); len(d.Stash) != 0 {
		t.Fatalf("after dropping: %+v", d)
	}
	keptFiles(t, folder, 0)
}
