package agent

import (
	"fmt"
	"strings"
	"testing"
)

func TestOutputReferences(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"ReadOutputGatePages", checkReadOutputGatePages},
		{"ReadOutputArgumentsAndErrors", checkReadOutputArgumentsAndErrors},
		{"OwnedFileReferences", checkOwnedFileReferences},
		{"default page", checkReadOutputDefaultPage},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkOwnedFileReferences(t *testing.T) {
	s := Spec{Role: "implementer", OutputDir: t.TempDir()}
	called := false
	s.ReadOutput = func(string) (string, error) { called = true; return "PRIVATE CALLBACK", nil }
	id := strings.Repeat("x", 80000)
	if err := WriteToolOutput(s.OutputDir, id, "ORIGINAL FILE"); err != nil {
		t.Fatal(err)
	}
	query := fullOutputReference(id)
	if err := WriteToolOutput(s.OutputDir, query, "LITERAL FILE"); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][2]string{{query, "ORIGINAL FILE"}, {OutputReference(query), "LITERAL FILE"}} {
		out, denied := invokeTool(t, s, "read_output", map[string]any{"call_id": row[0]})
		if denied || !strings.Contains(out, row[1]) {
			t.Fatal("output namespace changed identity", out)
		}
	}
	s.OutputDir = ""
	for _, ref := range []string{query, "output-file:../x", "output-file:" + strings.Repeat("z", 64)} {
		out, denied := invokeTool(t, s, "read_output", map[string]any{"call_id": ref})
		if denied || !strings.HasPrefix(out, "tool_error:") || strings.Contains(out, "PRIVATE CALLBACK") {
			t.Fatal("file query escaped its output owner", out)
		}
	}
	if called {
		t.Fatal("file-only output reference reached a DB callback")
	}
}

func checkReadOutputDefaultPage(t *testing.T) {
	s := Spec{Role: "implementer", ReadOutput: func(string) (string, error) {
		return strings.Repeat("line\n", 2001), nil
	}}
	out, denied := invokeTool(t, s, "read_output", map[string]any{"call_id": "stored"})
	if denied || len(filePage(t, "stored", out, 2001, 1)) != 2000 {
		t.Fatalf("default output page=%q denied=%v", out, denied)
	}
}

func checkReadOutputGatePages(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("界🙂abcd", 19000) + "--- FAIL: TestAtEnd"
	for _, role := range []string{"implementer", "reviewer"} {
		t.Run(role, func(t *testing.T) {
			s := Spec{Role: role, OutputDir: t.TempDir(), ReadOutput: func(id string) (string, error) {
				if id != "gate-12-3" {
					return "", fmt.Errorf("unknown call_id %q", id)
				}
				return text, nil
			}}
			if err := WriteToolOutput(s.OutputDir, "gate-12-3", "wrong file"); err != nil {
				t.Fatal(err)
			}
			readAllOutputPages(t, s, "gate-12-3", text)
			if err := WriteToolOutput(s.OutputDir, "call_gate-12-3", text); err != nil {
				t.Fatal(err)
			}
			readAllOutputPages(t, s, "call_gate-12-3", text)
			for _, id := range []string{"gate-12-4", "gate-12-3x", "gate--12-3", "gate-12-3\n"} {
				out, denied := invokeTool(t, s, "read_output", map[string]any{"call_id": id})
				if denied || !strings.HasPrefix(out, "tool_error:") {
					t.Fatalf("bad id %q: %q", id, out)
				}
			}
			s.ReadOutput = nil
			out, _ := invokeTool(t, s, "read_output", map[string]any{"call_id": "gate-12-3"})
			if !strings.Contains(out, "unavailable") {
				t.Fatalf("gate id used a file without a callback: %q", out)
			}
		})
	}
}

func checkReadOutputArgumentsAndErrors(t *testing.T) {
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
