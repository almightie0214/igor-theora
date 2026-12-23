package main_test

import (
	"encoding/json"
	"net/http"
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

// Words not sent yet, with their files, outlive the console, for the next new conversation and for one that exists.
// Sending them takes them from there, and another screen that still shows them cannot harm what was sent.
func TestChatDrafts(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) { return testdir.Text("Noted."), nil })
	c := startConsole(t, home, profile, model)
	const note = "Water the basil at dawn.\n"
	c.call("PUT", "/api/drafts", map[string]any{"input": map[string]any{"text": "Plan the garden", "files": c.attach("/api", codex.File{Name: "note.txt", Data: []byte(note)})}}, 200)
	c.stop()
	c = startConsole(t, home, profile, model)
	c.waitCleanup()
	left := c.drafts("/api").Input
	if left.Text != "Plan the garden" || len(left.Files) != 1 || string(c.call("GET", "/api/drafts/files/"+left.Files[0].Stored, nil, 200)) != note {
		t.Fatalf("after the restart: %+v", left)
	}
	events := c.events(t.Context(), "")
	c.listChatModels("openai")
	// Work started elsewhere leaves the box alone.
	c.call("POST", "/api/conversations", map[string]any{"model": modelTarget("openai", "chat"), "repo": projectRepo(t), "text": "Sweep the path"}, 200)
	if d := c.drafts("/api").Input; d.Text != left.Text || len(d.Files) != 1 {
		t.Fatalf("after other work began: %+v", d)
	}
	var created store.Conversation
	if err := json.Unmarshal(c.call("POST", "/api/conversations", map[string]any{"model": modelTarget("openai", "chat"), "repo": projectRepo(t), "text": left.Text, "files": left.Files, "boxed": true}, 200), &created); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + created.ID
	c.waitReply(events, path, "Noted.")
	if first := c.view(path).Items[0]; len(first.Files) != 1 || string(c.call("GET", first.Files[0].URL, nil, 200)) != note || c.drafts("/api").Input.Text != "" {
		t.Fatalf("sent words %+v, left %+v", first, c.drafts("/api"))
	}

	files := c.attach(path, codex.File{Name: "a.txt", Data: []byte("a")}, codex.File{Name: "b.txt", Data: []byte("b")})
	roses := map[string]any{"text": "And the roses?", "files": files[:1]}
	c.call("PUT", path+"/drafts", map[string]any{"input": roses, "stash": map[string]any{"text": "Later", "files": files[1:]}}, 200)
	c.call("POST", path+"/messages", roses, 200)
	c.waitReply(events, path, "Noted.")
	if d := c.drafts(path); d.Input.Text != "" || len(d.Stash) != 1 || string(c.call("GET", path+"/drafts/files/"+d.Stash[0].Files[0].Stored, nil, 200)) != "b" {
		t.Fatalf("after sending: %+v", d)
	}
	c.call("POST", path+"/messages", roses, 400)
	items := c.view(path).Items
	at := slices.IndexFunc(items, func(it conversation.Item) bool { return it.Text == "And the roses?" })
	if at < 0 || string(c.call("GET", items[at].Files[0].URL, nil, 200)) != "a" {
		t.Fatalf("the sent words after another screen sent their file again: %+v", items)
	}
}
