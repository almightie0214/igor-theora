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
	s, p := testSpec(t, response(call("reply", `{"text":"answer"}`)))
	s.Role = "briefer"
	s.RoleContracts = filepath.Join("..", "..", "roles")
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if p.requests[0].Instructions != string(data)+"\n\n"+briefToolInstructions {
		t.Fatal("contract not loaded")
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
