package main_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func (c *consoleTest) getJSON(path string, into any) {
	c.t.Helper()
	if err := json.Unmarshal([]byte(c.check("GET", path, "", "", nil, 200)), into); err != nil {
		c.t.Fatal(err)
	}
}

func consoleSession(t *testing.T) (*consoleTest, string, store.Checkpoint) {
	t.Helper()
	c := startConsole(t)
	id, err := c.db.AddTask("repo", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.db.StartRound(id, 1); err != nil {
		t.Fatal(err)
	}
	cp, err := c.db.StartSession(id, 1, "", "orchestrator", c.home)
	if err != nil {
		t.Fatal(err)
	}
	return c, id, cp
}

func TestConsoleSessionUsage(t *testing.T) {
	c, id, cp := consoleSession(t)
	if err := c.db.SaveModels(t.Context(), "p", map[string]codex.Model{"m": {Window: 100}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, input := range []int{10, 50} {
		if err := c.db.Usage(id, 1, "", "orchestrator", cp.ID, "p", "m", "a", codex.Usage{Input: input, Output: 3}); err != nil {
			t.Fatal(err)
		}
	}
	var detail struct{ Sessions []map[string]any }
	c.getJSON("/api/tasks/"+id, &detail)
	for key, want := range map[string]float64{"context_tokens": 50, "context_window": 100, "tokens": 66, "context_usage": 0.5} {
		if got := detail.Sessions[0][key]; got != want {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
}

func TestConsoleCommandOrder(t *testing.T) {
	c, id, first := consoleSession(t)
	second, err := c.db.StartSession(id, 1, "", "implementer", c.home)
	if err != nil {
		t.Fatal(err)
	}
	const call = `{"id":%d,"source":"model","item":{"type":"function_call","name":"shell","call_id":"%s","arguments":"{\"command\":\"dir\"}"}}
`
	writeFile(t, first.Path, fmt.Sprintf(call, 1, "a")+fmt.Sprintf(call, 2, "c"))
	writeFile(t, second.Path, fmt.Sprintf(call, 1, "b"))
	for _, e := range []struct{ path, call string }{{first.Path, "a"}, {second.Path, "b"}, {first.Path, "c"}} {
		if err := c.db.Event(id, 1, "", "implementer", "function_call", "shell "+e.call, e.path); err != nil {
			t.Fatal(err)
		}
	}
	order := func(cp store.Checkpoint) []int64 {
		var view struct {
			Commands []struct {
				Event int64 `json:"event_id"`
			}
		}
		c.getJSON(fmt.Sprintf("/api/tasks/%s/sessions/%d/transcript", id, cp.ID), &view)
		var ids []int64
		for _, row := range view.Commands {
			ids = append(ids, row.Event)
		}
		return ids
	}
	a, b := order(first), order(second)
	if len(a) != 2 || len(b) != 1 || a[0] == 0 || a[0] >= b[0] || b[0] >= a[1] {
		t.Fatalf("session event order: %v, %v", a, b)
	}
}

func TestConsoleSessionReads(t *testing.T) {
	c, id, cp := consoleSession(t)
	const limit = 256 << 10
	large := strings.Repeat("x", limit)
	writeFile(t, cp.Path, fmt.Sprintf(`{"id":1,"source":"instructions","item":"%s"}
{"id":2,"source":"tool","item":{"name":"shell"}}
{"id":3,"source":"head","item":{"Text":"first"}}
{"id":4,"source":"session","item":{}}
{"id":5,"source":"human","item":{"Text":"hello"}}
`, large))
	path := fmt.Sprintf("/api/tasks/%s/sessions/%d/", id, cp.ID)
	type item struct {
		ID, Bytes int
		Source    string
		Item      json.RawMessage
		Truncated bool
	}
	var head []item
	c.getJSON(path+"head", &head)
	prefix, err := json.Marshal("\"" + large[:limit-1])
	if err != nil {
		t.Fatal(err)
	}
	want := []item{
		{1, limit + 2, "instructions", prefix, true},
		{2, len(`{"name":"shell"}`), "tool", json.RawMessage(`{"name":"shell"}`), false},
		{3, len(`{"Text":"first"}`), "head", json.RawMessage(`{"Text":"first"}`), false},
	}
	if !reflect.DeepEqual(head, want) {
		t.Fatal("incorrect fixed head")
	}
	var got item
	c.getJSON(path+"entries/1", &got)
	want[0].Bytes = 0
	if !reflect.DeepEqual(got, want[0]) {
		t.Fatal("incorrect raw prefix")
	}
	c.getJSON(path+"entries/5", &got)
	if got.Truncated || got.Source != "human" || string(got.Item) != `{"Text":"hello"}` {
		t.Fatal(got)
	}
	for _, endpoint := range []string{path + "entries/6", path + "entries/bad", strings.Replace(path, "/"+id+"/", "/other/", 1) + "head", strings.Replace(path, "/"+id+"/", "/other/", 1) + "entries/1"} {
		c.check("GET", endpoint, "", "", nil, 404)
	}
}
