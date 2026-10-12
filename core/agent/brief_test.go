package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestBrieferContract(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "roles", "briefer", "agent.md"))
	if err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCount(data); n < 4000 || n > 16000 {
		t.Fatalf("contract characters: %d", n)
	}
	stuck, err := readSkill(filepath.Join("..", "..", "roles", "briefer", "skills", "explain-stuck.md"))
	if err != nil {
		t.Fatal(err)
	}
	usage, err := readSkill(filepath.Join("..", "..", "roles", "briefer", "skills", "usage-briefing.md"))
	if err != nil {
		t.Fatal(err)
	}
	first := call("skill", `{"name":"explain-stuck"}`)
	first.CallID = "stuck"
	second := call("skill", `{"name":"usage-briefing"}`)
	second.CallID = "usage"
	s, p := testSpec(t, response(first, second), response(call("reply", `{"text":"answer"}`)))
	s.Role = "briefer"
	s.RoleContracts = filepath.Join("..", "..", "roles")
	result, err := Run(context.Background(), s)
	if err != nil || result.Kind != "reply" || len(p.requests) != 2 {
		t.Fatalf("result=%+v err=%v requests=%d", result, err, len(p.requests))
	}
	block := "# Skills\n\nEach skill below is guidance for one situation. When your current step matches a description, call skill with that name; the guidance returns as the tool result. Skills add no tools or permissions, and the role contract above takes precedence.\n\n- explain-stuck: Use when the user asks why a Task is stuck, slow, failed, blocked, or waiting.\n- usage-briefing: Use when the user asks about token usage, cost, cache hits, budgets, or provider quota."
	want := string(data) + "\n\n" + briefToolInstructions + "\n\n" + block
	if p.requests[0].Instructions != want || p.requests[1].Instructions != want {
		t.Fatal("contract, tool instructions and skill block not loaded in order")
	}
	tools := p.requests[0].Tools
	if tools[len(tools)-1].Name != "skill" {
		t.Fatal("skill is not the last tool", tools)
	}
	if got := skillOutput(t, p.requests[1].Items, "stuck"); got != stuck.Body {
		t.Fatalf("explain-stuck output=%q", got)
	}
	if got := skillOutput(t, p.requests[1].Items, "usage"); got != usage.Body {
		t.Fatalf("usage-briefing output=%q", got)
	}
}

func TestBrieferSkillsContent(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "roles", "briefer")
	stuck, err := readSkill(filepath.Join(dir, "skills", "explain-stuck.md"))
	if err != nil {
		t.Fatal(err)
	}
	for anchor, words := range map[string][]string{
		"needs_input":        {"Maestro", "escalate", "limit=true"},
		"empty_candidate":    {"new attempt", "max_attempts"},
		"merged_gate_failed": {"same attempt", "max_fix_rounds"},
		"merge_conflict":     {"conflict round", "maxConflictRounds = 2"},
	} {
		briefTextContext(t, stuck.Body, "\n\n", anchor, words)
	}
	data, err := os.ReadFile(filepath.Join(dir, "agent.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(data), "\n## How to brief\n")
	if !found {
		t.Fatal("briefer contract missing How to brief section")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	briefTextContext(t, section, ".", "needs_input", []string{"Maestro"})
	for _, word := range []string{"Maestro", "escalate", "limit=true", "1,500", "explain-stuck", "usage-briefing"} {
		if !strings.Contains(section, word) {
			t.Errorf("How to brief missing %q", word)
		}
	}
	usage, err := readSkill(filepath.Join(dir, "skills", "usage-briefing.md"))
	if err != nil {
		t.Fatal(err)
	}
	briefTextContext(t, usage.Body, "\n\n", "max_total_tokens", []string{"cached", "Input − CachedInput + Output"})
}

// Check the whole paragraph or sentence containing the named condition,
// rather than accepting unrelated words elsewhere in the document.
func briefTextContext(t *testing.T, text, separator, anchor string, words []string) {
	found := false
	for _, unit := range strings.Split(text, separator) {
		if !strings.Contains(unit, anchor) {
			continue
		}
		found = true
		for _, word := range words {
			if !strings.Contains(unit, word) {
				t.Errorf("context for %q missing %q: %s", anchor, word, unit)
			}
		}
	}
	if !found {
		t.Errorf("text missing %q", anchor)
	}
}

type briefRecorder struct{ calls []string }

func (b *briefRecorder) Task(ref string) (string, error) {
	b.calls = append(b.calls, "task "+ref)
	return "task", nil
}
func (b *briefRecorder) Log(ref string, n int) (string, error) {
	b.calls = append(b.calls, fmt.Sprintf("log %s %d", ref, n))
	return "log", nil
}
func (b *briefRecorder) Usage(goal string) (string, error) {
	b.calls = append(b.calls, "usage "+goal)
	return "usage", nil
}
func (b *briefRecorder) Tell(ref, text string) (string, error) {
	b.calls = append(b.calls, "tell "+ref+" "+text)
	return "delivered", nil
}

func TestBrieferToolsAndTerminal(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("task", `{"ref":"g/t"}`), call("log", `{"ref":"g/t"}`), call("usage", `{}`), call("tell", `{"ref":"g/t","text":"unchanged"}`), call("reply", `{"text":"sent"}`), call("tell", `{"ref":"g/u","text":"ignored"}`)))
	b := &briefRecorder{}
	s.Role, s.Brief, s.Worktree = "briefer", b, ""
	result, err := Run(context.Background(), s)
	if err != nil || result.Kind != "reply" || result.Maestro.Text != "sent" {
		t.Fatal(result, err)
	}
	if !reflect.DeepEqual(b.calls, []string{"task g/t", "log g/t 30", "usage ", "tell g/t unchanged"}) {
		t.Fatal(b.calls)
	}
	names := []string{}
	for _, tool := range p.requests[0].Tools {
		names = append(names, tool.Name)
	}
	if !reflect.DeepEqual(names, []string{"task", "log", "usage", "tell", "reply"}) {
		t.Fatal(names)
	}
}

func TestBrieferRejectsInvalidTools(t *testing.T) {
	t.Parallel()
	b := &briefRecorder{}
	for _, c := range []codex.Item{
		call("task", `{}`), call("task", `{"ref":null}`), call("task", `{"ref":"g/t","text":"extra"}`),
		call("tell", `{"ref":"g/t","text":" "}`), call("log", `{"ref":"g/t","limit":101}`), call("log", `{"ref":"g/t","limit":-1}`),
		call("answer", `{"text":"not allowed"}`), call("read_file", `{"path":"file"}`), call("run", `{"argv":["go"]}`),
	} {
		if _, err := briefRead(b, c); err == nil {
			t.Fatalf("accepted %+v", c)
		}
	}
	if len(b.calls) != 0 {
		t.Fatal(b.calls)
	}
	s, p := testSpec(t, response(call("reply", `{"text":" "}`)), response(call("reply", `{"text":"ok"}`)))
	s.Role, s.Brief = "briefer", b
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.requests[1].Items[len(p.requests[1].Items)-1].Output, "tool_error") {
		t.Fatal(p.requests)
	}
}
