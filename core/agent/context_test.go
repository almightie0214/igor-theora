package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestNoElisionBeforeRequest(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("x", 60000)
	var calls []codex.Item
	for i := 0; i < 8; i++ {
		item := call("read_file", `{"path":"large"}`)
		item.CallID = string(rune('a' + i))
		calls = append(calls, item)
	}
	first := response(calls...)
	first.Usage.Input = 10
	s, p := testSpec(t, first, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.ContextTokens = 10000000
	s.Limits.NoProgressWindow = 16
	if err := os.WriteFile(filepath.Join(s.Worktree, "large"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, item := range p.requests[1].Items {
		if item.Kind != "function_call_output" {
			continue
		}
		count++
		if !strings.Contains(item.Output, text) || strings.Contains(item.Output, "[elided:") {
			t.Fatalf("tool output changed: %d bytes", len(item.Output))
		}
	}
	if count != 8 {
		t.Fatalf("outputs=%d; want 8", count)
	}
}
