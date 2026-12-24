package main_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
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

// unsent reads the words of the new conversations that were not sent, the latest first.
func (c *testConsole) unsent() (boxes []store.Drafts) {
	c.t.Helper()
	var list []store.Unsent
	c.get("/api/unsent", &list)
	for _, u := range list {
		var d store.Drafts
		c.get("/api/drafts?box="+strconv.FormatInt(u.ID, 10), &d)
		boxes = append(boxes, d)
	}
	return boxes
}

// Words not sent yet, with their files, outlive the console, for every new conversation and for one that exists.
// Sending them takes them from there, and another screen that still shows them cannot harm what was sent.
func TestChatDrafts(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	model := testdir.ModelServer(t, func(*http.Request, codex.Request) (codex.Response, error) { return testdir.Text("Noted."), nil })
	c := startConsole(t, home, profile, model)
	const note = "Water the basil at dawn.\n"
	repo := projectRepo(t)
	c.call("PUT", "/api/drafts", map[string]any{"input": map[string]any{"text": "Plan the garden", "files": c.attach("/api", codex.File{Name: "note.txt", Data: []byte(note)})}}, 200)
	c.call("PUT", "/api/drafts", map[string]any{"input": map[string]any{"text": "Paint the fence"}, "start": map[string]any{"project": repo, "mode": "full", "model": modelTarget("openai", "chat")}}, 200)
	c.stop()
	c = startConsole(t, home, profile, model)
	c.waitCleanup()
	boxes := c.unsent()
	if len(boxes) != 2 {
		t.Fatalf("after the restart: %+v", boxes)
	}
	left := boxes[1].Input
	if left.Text != "Plan the garden" || string(c.call("GET", "/api/drafts/files/"+left.Files[0].Stored, nil, 200)) != note {
		t.Fatalf("after the restart: %+v", left)
	}
	fence := map[string]any{"text": boxes[0].Input.Text, "project": boxes[0].Start.Project, "mode": boxes[0].Start.Mode, "model": boxes[0].Start.Model.Model}
	if want := map[string]any{"text": "Paint the fence", "project": repo, "mode": "full", "model": "chat"}; !maps.Equal(fence, want) {
		t.Fatalf("after the restart: %v, want %v", fence, want)
	}
	events := c.events(t.Context(), "")
	c.listChatModels("openai")
	var created store.Conversation
	if err := json.Unmarshal(c.call("POST", "/api/conversations", map[string]any{"model": modelTarget("openai", "chat"), "project": repo, "text": left.Text, "files": left.Files, "box": left.ID}, 200), &created); err != nil {
		t.Fatal(err)
	}
	path := "/api/conversations/" + created.ID
	c.waitReply(events, path, "Noted.")
	if first := c.view(path).Items[0]; len(first.Files) != 1 || string(c.call("GET", first.Files[0].URL, nil, 200)) != note {
		t.Fatalf("sent words %+v", first)
	}
	if boxes := c.unsent(); len(boxes) != 1 || boxes[0].Input.Text != "Paint the fence" {
		t.Fatalf("after sending one of them: %+v", boxes)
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
