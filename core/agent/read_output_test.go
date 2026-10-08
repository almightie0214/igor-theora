package agent

import (
	"fmt"
	"strings"
	"testing"
)

func TestReadOutputArgumentsAndErrors(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"implementer", "reviewer"} {
		s := Spec{Role: role, ReadOutput: func(id string) (string, error) {
			if id == "empty" {
				return "", nil
			}
			return "", fmt.Errorf("unknown call_id %q", id)
		}}
		for _, args := range []map[string]any{
			{}, {"call_id": nil}, {"call_id": 1}, {"call_id": ""}, {"call_id": "missing"},
			{"call_id": "empty", "offset": -1}, {"call_id": "empty", "limit": -1},
			{"call_id": "empty", "limit": 2001}, {"call_id": "empty", "path": "file"},
			{"call_id": "empty", "offset": nil}, {"call_id": "empty", "limit": 1.5},
		} {
			out, denied := invokeTool(t, s, "read_output", args)
			if denied || !strings.HasPrefix(out, "tool_error: ") {
				t.Fatalf("%s args=%v out=%q denied=%v", role, args, out, denied)
			}
		}
		out, denied := invokeTool(t, s, "read_output", map[string]any{"call_id": "empty"})
		if denied || out != "empty: 0 lines, showing 0-0\n" {
			t.Fatalf("empty output=%q denied=%v", out, denied)
		}
		s.ReadOutput = nil
		out, denied = invokeTool(t, s, "read_output", map[string]any{"call_id": "empty"})
		if denied || !strings.Contains(out, "unavailable") {
			t.Fatalf("absent callback=%q denied=%v", out, denied)
		}
	}
}
