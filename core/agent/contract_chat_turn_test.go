package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestDesignReadOnlyChat(t *testing.T) {
	for _, cli := range []bool{false, true} {
		t.Run(fmt.Sprintf("cli=%t", cli), func(t *testing.T) { checkDesignReadOnlyChat(t, cli) })
	}
}

func checkDesignReadOnlyChat(t *testing.T, cli bool) {
	s, p := testSpec(t)
	s.Role = "designer"
	putSkillText(t, filepath.Join(s.Worktree, "note.txt"), "repository evidence")
	outside := filepath.Join(t.TempDir(), "private.txt")
	putSkillText(t, outside, "outside evidence")
	raw, err := json.Marshal(map[string]string{"path": outside})
	if err != nil {
		t.Fatal(err)
	}
	calls := []codex.Item{
		call("read_file", `{"path":"note.txt"}`), call("list_dir", `{"path":"."}`),
		call("read_file", string(raw)), call("read_file", `{"path":"../private.txt"}`),
		call("read_file", `{"path":"{tmp}/private.txt"}`),
		call("write_file", `{"path":"note.txt","content":"changed"}`),
		call("edit_file", `{"path":"note.txt","old":"repository","new":"changed"}`),
		call("delete_file", `{"path":"note.txt"}`), call("run", `{"argv":["arbitrary"]}`),
		call("save_draft", `{"design":"saved design","goal":{"id":"draft"}}`),
		call("goal_show", `{"goal":"G-1"}`), call("project_list", `{}`),
	}
	for i := range calls {
		calls[i].CallID = string(rune('a' + i))
	}
	p.responses = []codex.Response{response(calls...), response(call("reply", `{"text":"done"}`))}
	for i := range p.responses {
		p.responses[i].Agent = cli
	}
	draft := &draftRecorder{out: "saved"}
	s.Design = draft
	result, err := Run(t.Context(), s)
	if err != nil || result.Reply == nil || result.Reply.Text != "done" || len(p.requests) != 2 {
		t.Fatal(result, err)
	}
	checkDesignReadOnlyResults(t, p.requests, calls)
	data, err := os.ReadFile(filepath.Join(s.Worktree, "note.txt"))
	if err != nil || string(data) != "repository evidence" || len(draft.arguments) != 1 {
		t.Fatal(string(data), err, draft.arguments)
	}
	assertAnsweredCalls(t, result.Conversation.Items)
}

func checkDesignReadOnlyResults(t *testing.T, requests []codex.Request, calls []codex.Item) {
	for _, tool := range requests[0].Tools {
		switch tool.Name {
		case "write_file", "edit_file", "delete_file", "run", "read_output":
			t.Fatalf("designer exposed %s", tool.Name)
		}
	}
	for i, c := range calls {
		out := skillOutput(t, requests[1].Items, c.CallID)
		if i < 2 && !strings.Contains(out, map[int]string{0: "repository evidence", 1: "note.txt"}[i]) {
			t.Fatal(out)
		}
		if i >= 2 && i < 5 && !strings.HasPrefix(out, "tool_denied:") {
			t.Fatalf("outside read %s: %s", c.Arguments, out)
		}
		if i >= 5 && i < 9 && out != "unknown tool: "+c.Name {
			t.Fatal(out)
		}
	}
}

func TestDesignRepositorySearch(t *testing.T) {
	s, _ := testSpec(t)
	s.Role = "designer"
	putSkillText(t, filepath.Join(s.Worktree, "note.txt"), "repository evidence")
	executor := &scriptedExecutor{git: func(argv []string) (string, error) {
		if slices.Contains(argv, "--ignored") {
			return "", nil
		}
		return "H note.txt\x00", nil
	}}
	s.executor = executor
	out, denied := invokeTool(t, s, "search", map[string]any{"pattern": "evidence"})
	if denied || !strings.Contains(out, "note.txt:1:repository evidence") {
		t.Fatal(out, denied)
	}
	for _, tool := range []string{"read_file", "list_dir", "search"} {
		for _, path := range []string{t.TempDir(), "../outside"} {
			args := map[string]any{"path": path}
			if tool == "search" {
				args["pattern"] = "evidence"
			}
			out, denied := invokeTool(t, s, tool, args)
			if !denied || !strings.HasPrefix(out, "tool_denied:") {
				t.Fatal(tool, path, out, denied)
			}
		}
	}
	if len(executor.gitCalls) != 2 {
		t.Fatal("outside search executed Git", executor.gitCalls)
	}
}
