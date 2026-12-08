package main_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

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
	cp, err := c.db.StartSession(id, "", "orchestrator", c.home)
	if err != nil {
		t.Fatal(err)
	}
	return c, id, cp
}

// D29: one session's head, raw entries, commands (with a shell output that overflowed to a file)
// and context use; commands of two sessions keep the order of their events.
func TestConsoleSessionReads(t *testing.T) {
	t.Parallel()
	c, id, cp := consoleSession(t)
	second, err := c.db.StartSession(id, "", "implementer", c.home)
	if err != nil {
		t.Fatal(err)
	}
	const limit = 256 << 10
	large := strings.Repeat("x", limit)
	const call = `{"id":%d,"source":"model","item":{"type":"function_call","name":"shell","call_id":"%s","arguments":"{\"command\":\"dir\"}"}}
`
	const file = `C:\run\shell-output\stdout-1.log`
	output, err := json.Marshal("exit 7\nstdout:\nhead\n[... truncated: 10500 bytes; full output in " + file + " ...]\n1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, cp.Path, fmt.Sprintf(`{"id":1,"source":"instructions","item":"%s"}
{"id":2,"source":"tool","item":{"name":"shell"}}
{"id":3,"source":"head","item":{"Text":"first"}}
{"id":4,"source":"session","item":{}}
{"id":5,"source":"human","item":{"Text":"hello"}}
`, large)+fmt.Sprintf(call, 6, "a")+
		fmt.Sprintf(`{"id":7,"source":"tool_output","item":{"type":"function_call_output","call_id":"a","output":%s},"work":{"item":6,"action":"shell","command":"dir","exit_code":7}}
`, output)+fmt.Sprintf(call, 8, "c"))
	writeFile(t, second.Path, fmt.Sprintf(call, 1, "b"))
	for _, e := range []struct{ path, call string }{{cp.Path, "a"}, {second.Path, "b"}, {cp.Path, "c"}} {
		if err := c.db.Event(id, 1, "", "implementer", "function_call", "shell "+e.call, e.path); err != nil {
			t.Fatal(err)
		}
	}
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
	for _, endpoint := range []string{path + "entries/9", path + "entries/bad", strings.Replace(path, "/"+id+"/", "/other/", 1) + "head", strings.Replace(path, "/"+id+"/", "/other/", 1) + "entries/1"} {
		c.check("GET", endpoint, "", "", nil, 404)
	}
	c.cliCommands(id, cp, second, file)
	c.cliSessionUsage(id, cp)
}

type cliCommandView struct {
	Event       int64 `json:"event_id"`
	Command     string
	Exit        *int     `json:"exit_code"`
	OutputBytes int64    `json:"output_bytes"`
	Tail        []string `json:"output_tail"`
	Files       []struct {
		Path  string
		Bytes int64
	} `json:"output_files"`
	Truncated bool
}

func (c *consoleTest) cliCommands(id string, first, second store.Checkpoint, file string) {
	t := c.t
	t.Helper()
	commands := func(cp store.Checkpoint) []cliCommandView {
		var view struct{ Commands []cliCommandView }
		c.getJSON(fmt.Sprintf("/api/tasks/%s/sessions/%d/transcript", id, cp.ID), &view)
		return view.Commands
	}
	a, b := commands(first), commands(second)
	if len(a) != 2 || len(b) != 1 || a[0].Event == 0 || a[0].Event >= b[0].Event || b[0].Event >= a[1].Event {
		t.Fatalf("session event order: %+v, %+v", a, b)
	}
	shell := a[0]
	if shell.Command != "dir" || shell.Exit == nil || *shell.Exit != 7 || !shell.Truncated || shell.OutputBytes != 10500 ||
		!slices.Equal(shell.Tail, []string{"3", "4", "5", "6", "7", "8", "9", "10"}) || len(shell.Files) != 1 || shell.Files[0].Path != file || shell.Files[0].Bytes != 10500 {
		t.Fatalf("overflowed shell output: %+v", shell)
	}
}

func (c *consoleTest) cliSessionUsage(id string, cp store.Checkpoint) {
	t := c.t
	t.Helper()
	if err := c.db.SaveModels(t.Context(), "p", map[string]codex.Model{"m": {Window: 100}}); err != nil {
		t.Fatal(err)
	}
	for _, input := range []int{10, 50} {
		if err := c.db.Usage(id, 1, "", "orchestrator", cp.ID, "p", "m", "a", codex.Usage{Input: input, Output: 3}); err != nil {
			t.Fatal(err)
		}
	}
	var detail struct{ Sessions []map[string]any }
	c.getJSON("/api/tasks/"+id, &detail)
	usage := detail.Sessions[0]["usage"].(map[string]any)
	if usage["new_input"] != float64(60) || usage["output"] != float64(6) || usage["cache_unknown"] != float64(2) || usage["cache_percent"] != nil {
		t.Fatalf("session usage %+v", usage)
	}
	for key, want := range map[string]float64{"context_tokens": 50, "context_window": 100, "context_usage": 0.5} {
		if got := detail.Sessions[0][key]; got != want {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
}
