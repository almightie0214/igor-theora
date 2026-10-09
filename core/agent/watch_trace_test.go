package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestWatchTraceOmitsReasoningAndFoldsOldest(t *testing.T) {
	s, _ := watchSpec(t)
	if err := os.WriteFile(filepath.Join(s.Worktree, "file.txt"), []byte("changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	items := []codex.Item{
		{Kind: "message", Role: "user", Text: "packet must not appear"},
		{Kind: "reasoning", Text: "secret thought", Raw: json.RawMessage(`{"secret":"secret raw"}`)},
		{Kind: "message", Role: "assistant", Text: "I claim this is necessary."},
		{Kind: "function_call", Name: "edit_file", CallID: "edit", Arguments: `{"path":"file.txt"}`},
		{Kind: "function_call_output", CallID: "edit", Output: "ok\nsecond line"},
	}
	for _, heading := range []string{"# Round 2", "# Restart", "# Operator answer", "# Direction check", "# Checkpoint"} {
		items = append(items, codex.Item{Kind: "message", Role: "user", Text: heading + "\n\nfull engine body"})
	}
	trace, err := watchTrace(context.Background(), s, items)
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"secret thought", "secret raw", "packet must not appear"} {
		if strings.Contains(trace, unwanted) {
			t.Fatalf("trace leaked %s", unwanted)
		}
	}
	for _, wanted := range []string{"1. edit_file({\"path\":\"file.txt\"}) → ok second line", "I claim this is necessary.", "# Direction check\n\nfull engine body", "# Changes", " M file.txt", "file.txt |", "-base", "+changed"} {
		if !strings.Contains(trace, wanted) {
			t.Fatalf("missing %q in %s", wanted, trace)
		}
	}
	testWatchFoldAndLimits(t)
}

func testWatchFoldAndLimits(t *testing.T) {
	items := []codex.Item{{Kind: "message", Role: "user", Text: "packet"}}
	var lines []string
	for i := 0; i < 80; i++ {
		text := fmt.Sprintf("line-%02d %s", i, strings.Repeat("x", 1992))
		items = append(items, codex.Item{Kind: "message", Role: "assistant", Text: text})
		lines = append(lines, runeHead(text, 2000))
	}
	trace := watchConversation(items)
	heading, body, _ := strings.Cut(trace, "\n")
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(heading, "["), " earlier lines omitted]"))
	if err != nil || n <= 0 || len(trace) > 64<<10 || body != strings.Join(lines[n:], "\n") {
		t.Fatalf("heading=%q bytes=%d err=%v", heading, len(trace), err)
	}
	if len(strings.Join(lines[n-1:], "\n")) <= 64<<10 {
		t.Fatal("fold discarded an unnecessary line")
	}
	checkpoint := codex.Item{Kind: "message", Role: "user", Text: "# Checkpoint\n" + strings.Repeat("c", 9000)}
	bounded := watchConversation([]codex.Item{items[0], checkpoint})
	if len(bounded) > 8<<10 || !strings.Contains(bounded, "[truncated ") {
		t.Fatalf("checkpoint bytes=%d", len(bounded))
	}
	args := strings.Repeat("한", 130)
	out := strings.Repeat("결", 90)
	got := watchConversation([]codex.Item{items[0], {Kind: "function_call", CallID: "a", Name: "search", Arguments: args}, {Kind: "function_call_output", CallID: "a", Output: out}})
	if got != "1. search("+strings.Repeat("한", 120)+") → "+strings.Repeat("결", 80) {
		t.Fatalf("heads=%q", got)
	}
}

func TestWatchChangesClipsDiffTail(t *testing.T) {
	s, _ := watchSpec(t)
	if err := os.WriteFile(filepath.Join(s.Worktree, "file.txt"), []byte(strings.Repeat("large line\n", 10000)), 0600); err != nil {
		t.Fatal(err)
	}
	trace, err := watchTrace(context.Background(), s, []codex.Item{{Kind: "message", Role: "user", Text: "packet"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(trace, "# Changes") || !strings.Contains(trace, "@@") || !strings.Contains(trace, "[truncated ") {
		t.Fatalf("trace bytes=%d", len(trace))
	}
}

func TestCompactionProtectsLatestDirectionCheck(t *testing.T) {
	items := compactionPacket()
	old := codex.Item{Kind: "message", Role: "user", Text: "# Direction check\n\n" + strings.Repeat("old", 500)}
	latest := codex.Item{Kind: "message", Role: "user", Text: "# Direction check\n\ncurrent instruction"}
	items = append(items, old)
	items = append(items, compactionExchange("old", 1000)...)
	start := len(items)
	items = append(items, latest)
	items = append(items, compactionExchange("latest", 10)...)
	plan, err := planCompaction(items, 1500)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Suffix, items[start:]) || len(plan.Removed) != start-1 || plan.Removed[0] != 1 {
		t.Fatalf("plan=%+v", plan)
	}
}

func TestBabysitterEndsWithOkOrNudge(t *testing.T) {
	for _, name := range []string{"ok", "nudge"} {
		t.Run(name, func(t *testing.T) {
			end := call(name, `{}`)
			want := &WatchResult{Action: name}
			if name == "nudge" {
				end.Arguments = `{"text":"Check this premise."}`
				want.Text = "Check this premise."
			}
			s, p := testSpec(t, response(end, call("write_file", `{"path":"bad","content":"bad"}`)))
			s.Role = "babysitter"
			s.RoleContracts = filepath.Join("..", "..", "roles")
			r, err := Run(context.Background(), s)
			if err != nil || !reflect.DeepEqual(r.Watch, want) || len(p.requests) != 1 {
				t.Fatalf("result=%+v err=%v", r, err)
			}
			var names []string
			for _, tool := range p.requests[0].Tools {
				names = append(names, tool.Name)
			}
			if !reflect.DeepEqual(names, []string{"read_file", "list_dir", "search", "ok", "nudge"}) {
				t.Fatalf("tools=%v", names)
			}
			if !strings.Contains(p.requests[0].Instructions, watchToolInstructions) || strings.Contains(p.requests[0].Instructions, toolInstructions) {
				t.Fatal("wrong tool instructions")
			}
			if len(r.Conversation.Items) != 3 {
				t.Fatalf("ignored call retained: %+v", r.Conversation)
			}
		})
	}
	t.Run("invalid calls and boundaries", testBabysitterInvalidCalls)
}

func testBabysitterInvalidCalls(t *testing.T) {
	entries := []struct{ name, args, want string }{
		{"nudge", `{"text":"` + strings.Repeat("한", 2001) + `"}`, "tool_error:"},
		{"nudge", `{}`, "tool_error:"},
		{"ok", `{"text":"not allowed"}`, "tool_error:"},
		{"run", `{"argv":["go","test"]}`, "unknown tool:"},
		{"write_file", `{"path":"file.txt","content":"bad"}`, "unknown tool:"},
		{"edit_file", `{"path":"file.txt","old":"a","new":"b"}`, "unknown tool:"},
		{"delete_file", `{"path":"file.txt"}`, "unknown tool:"},
		{"read_output", `{"call_id":"a"}`, "unknown tool:"},
		{"read_file", `{"path":".git/config"}`, "tool_denied:"},
		{"list_dir", `{"path":".theora"}`, "tool_denied:"},
		{"search", `{"path":".git","pattern":"x"}`, "tool_denied:"},
	}
	for _, entry := range entries {
		t.Run(entry.name+entry.args, func(t *testing.T) {
			s, p := testSpec(t, response(call(entry.name, entry.args)), response(call("ok", `{}`)))
			s.Role = "babysitter"
			r, err := Run(context.Background(), s)
			if err != nil || r.Watch.Action != "ok" || !strings.HasPrefix(p.requests[1].Items[len(p.requests[1].Items)-1].Output, entry.want) {
				t.Fatalf("result=%+v err=%v requests=%+v", r, err, p.requests)
			}
		})
	}
}
