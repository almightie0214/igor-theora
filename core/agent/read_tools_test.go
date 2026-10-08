package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReadFileHeaderAndDefaultLimit(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir()}
	var data strings.Builder
	for i := 1; i <= 500; i++ {
		fmt.Fprintf(&data, "line %d\n", i)
	}
	if err := os.WriteFile(filepath.Join(spec.Worktree, "file.txt"), []byte(data.String()), 0600); err != nil {
		t.Fatal(err)
	}
	out, denied := invokeTool(t, spec, "read_file", map[string]any{"path": "file.txt"})
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if denied || len(lines) != 201 || lines[0] != "file.txt: 500 lines, showing 1-200" {
		t.Fatalf("denied=%v lines=%d header=%q", denied, len(lines), lines[0])
	}
	for i := 1; i <= 200; i++ {
		if lines[i] != fmt.Sprintf("%d: line %d", i, i) {
			t.Fatalf("line %d: %q", i, lines[i])
		}
	}
	for _, tc := range []struct {
		offset, limit int
		header        string
		count         int
	}{
		{195, 10, "195-204", 10},
		{495, 2000, "495-500", 6},
		{1, 2000, "1-500", 500},
		{501, 1, "0-0", 0},
	} {
		out, denied = invokeTool(t, spec, "read_file", map[string]any{"path": "file.txt", "offset": tc.offset, "limit": tc.limit})
		if denied || !strings.HasPrefix(out, "file.txt: 500 lines, showing "+tc.header+"\n") || strings.Count(out, "\n") != tc.count+1 {
			t.Fatalf("offset=%d limit=%d output=%q", tc.offset, tc.limit, out)
		}
	}
}

func TestReadFileHeaderLineCounts(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "reviewer", Worktree: t.TempDir()}
	for _, tc := range []struct{ data, want string }{
		{"", "file: 0 lines, showing 0-0\n"},
		{"one", "file: 1 lines, showing 1-1\n1: one\n"},
		{"one\n", "file: 1 lines, showing 1-1\n1: one\n"},
		{"\n\n", "file: 2 lines, showing 1-2\n1: \n2: \n"},
	} {
		if err := os.WriteFile(filepath.Join(spec.Worktree, "file"), []byte(tc.data), 0600); err != nil {
			t.Fatal(err)
		}
		out, denied := invokeTool(t, spec, "read_file", map[string]any{"path": "file"})
		if denied || out != tc.want {
			t.Fatalf("data=%q output=%q", tc.data, out)
		}
	}
}

func TestRunOutputKeepsTail(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir(), RunAllow: [][]string{{os.Args[0], "-test.run=TestToolProcess", "--"}}}
	out, denied := invokeTool(t, spec, "run", map[string]any{"argv": append(append([]string{}, spec.RunAllow[0]...), "tail")})
	if denied || len(out) > toolOutputLimit || !strings.Contains(out, "\nLAST LINE\n\n[exit 7]\n") || !strings.HasSuffix(out, "exit status 7") {
		t.Fatalf("denied=%v len=%d tail=%q", denied, len(out), out[max(0, len(out)-120):])
	}
	data := "FIRST LINE\n" + strings.Repeat("h", 20000) + strings.Repeat("m", 40000) + strings.Repeat("t", 60000) + "\nLAST LINE\n"
	assertHeadTailOutput(t, out[:strings.LastIndex(out, "\n[exit 7]")], data, false)
}

func TestSearchOutputKeepsTail(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "reviewer", Worktree: t.TempDir()}
	toolGit(t, spec.Worktree, "init", "-q")
	var data, result strings.Builder
	for i := 1; i <= 150; i++ {
		line := fmt.Sprintf("match-%03d %s", i, strings.Repeat("x", 800))
		fmt.Fprintln(&data, line)
		fmt.Fprintf(&result, "file.txt:%d:%s\n", i, line)
	}
	if err := os.WriteFile(filepath.Join(spec.Worktree, "file.txt"), []byte(data.String()), 0600); err != nil {
		t.Fatal(err)
	}
	out, denied := invokeTool(t, spec, "search", map[string]any{"pattern": "match-"})
	if denied || len(out) > toolOutputLimit || !strings.HasPrefix(out, "file.txt:1:match-001") || !strings.HasSuffix(out, strings.Repeat("x", 800)+"\n") || !strings.Contains(out, "file.txt:150:match-150") {
		t.Fatalf("denied=%v len=%d tail=%q", denied, len(out), out[max(0, len(out)-120):])
	}
	assertHeadTailOutput(t, out, result.String(), false)
}

func assertHeadTailOutput(t *testing.T, out, original string, atLeast bool) {
	start := strings.Index(out, "\n[truncated ")
	if start < 0 {
		t.Fatal("missing truncation marker")
	}
	end := strings.Index(out[start:], "]\n")
	if end < 0 {
		t.Fatal("missing marker end")
	}
	end += start + 2
	head, tail := out[:start], out[end:]
	if !strings.HasPrefix(original, head) || !strings.HasSuffix(original, tail) {
		t.Fatal("head or tail changed")
	}
	if delta := len(tail) - 3*len(head); delta < 0 || delta > 12 {
		t.Fatalf("head=%d tail=%d", len(head), len(tail))
	}
	count := len(original) - len(head) - len(tail)
	prefix := ""
	if atLeast {
		prefix = "at least "
		count++
	}
	if out[start:end] != fmt.Sprintf("\n[truncated %s%d bytes]\n", prefix, count) {
		t.Fatalf("marker=%q count=%d", out[start:end], count)
	}
	if !utf8.ValidString(out) {
		t.Fatal("output cuts a UTF-8 character")
	}
}

func TestHeadTailOutputUTF8AndCounts(t *testing.T) {
	t.Parallel()
	for _, text := range []string{strings.Repeat("a", 1000), strings.Repeat("가😀", 1000)} {
		for _, atLeast := range []bool{false, true} {
			out := clipHeadTailOutput(text, 200, atLeast)
			if len(out) > 200 {
				t.Fatalf("length=%d", len(out))
			}
			assertHeadTailOutput(t, out, text, atLeast)
		}
	}
	if out := clipHeadTailOutput("short\n", 200, false); out != "short\n" {
		t.Fatalf("untruncated output=%q", out)
	}
}
