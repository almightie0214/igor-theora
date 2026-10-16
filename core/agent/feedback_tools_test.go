package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestDirectoryLinkResolution(t *testing.T) {
	t.Parallel()
	base, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(base, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	toolDirectoryLink(t, outside, filepath.Join(base, "outside"))
	toolDirectoryLink(t, filepath.Join(base, ".git"), filepath.Join(base, "protected"))
	for _, path := range []string{"outside", "outside/secret", "outside/missing", "protected/config"} {
		root, _, err := checkedPath(base, path)
		if root != nil {
			root.Close()
		}
		var denied pathDenial
		if !errors.As(err, &denied) {
			t.Fatalf("path=%q error=%v; expected typed boundary denial", path, err)
		}
	}
	alias := filepath.Join(t.TempDir(), "worktree")
	toolDirectoryLink(t, outside, alias)
	root, path, err := checkedPath(alias, "secret")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	data, err := root.ReadFile(path)
	if err != nil || string(data) != "private" {
		t.Fatalf("worktree alias data=%q error=%v", data, err)
	}
}

func TestDirectoryLinkCycleReportsToolError(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	path := filepath.Join(base, "cycle")
	toolDirectoryLink(t, path, path)
	out, denied := invokeTool(t, Spec{Role: "implementer", Worktree: base}, "read_file", map[string]string{"path": "cycle/missing"})
	if denied || !strings.Contains(out, "tool_error: too many directory links") {
		t.Fatalf("cycle output=%q denied=%v", out, denied)
	}
}

func TestMissingFilesDoNotExhaustDenials(t *testing.T) {
	t.Parallel()
	var replies []codex.Response
	for i := 0; i < 10; i++ {
		replies = append(replies, response(call("read_file", fmt.Sprintf(`{"path":"missing-%d"}`, i))))
	}
	replies = append(replies, response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s, p := testSpec(t, replies...)
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "submit" || len(p.requests) != 11 {
		t.Fatalf("result=%+v requests=%d error=%v", r, len(p.requests), err)
	}
	for _, req := range p.requests[1:] {
		out := req.Items[len(req.Items)-1].Output
		if !strings.HasPrefix(out, "tool_error: ") || strings.Contains(out, s.Worktree) {
			t.Fatalf("missing file output=%q", out)
		}
	}
}

func TestOrdinaryToolErrorsDoNotCountAsDenials(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "implementer", Worktree: t.TempDir()}
	// Stop Git from discovering an enclosing repository when temp files live there.
	if err := os.WriteFile(filepath.Join(s.Worktree, ".git"), []byte("gitdir: missing-git-directory\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, args string }{
		{"read_file", `{"path":"missing"}`},
		{"list_dir", `{"path":"missing"}`},
		{"read_file", `{`},
		{"read_file", `{}`},
		{"read_file", `{"path":null}`},
		{"read_file", `{"path":"file","unknown":true}`},
		{"search", `{"pattern":"["}`},
		{"search", `{"pattern":"needle","glob":"["}`},
		{"search", `{"pattern":"needle"}`},
		{"diff", `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.name+tc.args, func(t *testing.T) {
			s.Role = "implementer"
			if tc.name == "diff" {
				s.Role = "reviewer"
			}
			out, denied := executeTool(context.Background(), s, call(tc.name, tc.args))
			if denied || !strings.HasPrefix(out, "tool_error: ") || strings.Contains(out, s.Worktree) {
				t.Fatalf("output=%q denied=%v", out, denied)
			}
		})
	}
}

func TestRunAllowlistFailuresCountAsDenials(t *testing.T) {
	t.Parallel()
	var replies []codex.Response
	for i := 0; i < 10; i++ {
		replies = append(replies, response(call("run", fmt.Sprintf(`{"argv":["not-allowed","%d"]}`, i))))
	}
	s, p := testSpec(t, replies...)
	_, err := Run(context.Background(), s)
	assertFailure(t, err, "tool_denied")
	if len(p.requests) != 10 {
		t.Fatalf("requests=%d", len(p.requests))
	}
}

func TestTruncatedOutputRetainsUTF8AndByteCount(t *testing.T) {
	t.Parallel()
	for _, symbol := range []string{"é", "한", "🙂"} {
		for _, limit := range []int{100, toolOutputLimit, 512 << 10} {
			text := strings.Repeat(symbol, limit)
			for _, atLeast := range []bool{false, true} {
				out := truncatedOutput(text, limit, atLeast)
				assertTruncatedText(t, out, text, limit, atLeast)
			}
			capture := countedOutput{limit: limit}
			for i := 0; i < len(text); i += 17 {
				_, _ = capture.Write([]byte(text[i:min(i+17, len(text))]))
			}
			assertTruncatedText(t, capture.result(), text, limit, false)
		}
	}
}

func TestReadOutputGatePages(t *testing.T) {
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
			if err := os.WriteFile(filepath.Join(s.OutputDir, "gate-12-3.txt"), []byte("wrong file"), 0600); err != nil {
				t.Fatal(err)
			}
			readAllOutputPages(t, s, "gate-12-3", text)
			// Real call IDs still use the output file, not the gate callback.
			if err := os.WriteFile(filepath.Join(s.OutputDir, "call_gate-12-3.txt"), []byte(text), 0600); err != nil {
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

func readAllOutputPages(t *testing.T, s Spec, id, want string) {
	var all strings.Builder
	offset := 1
	for page := 0; page < 30; page++ {
		out, denied := invokeTool(t, s, "read_output", map[string]any{"call_id": id, "offset": offset, "limit": 2000})
		if denied || len(out) > toolOutputLimit || !utf8.ValidString(out) || strings.Contains(out, "[truncated") {
			t.Fatalf("invalid page: bytes=%d denied=%v", len(out), denied)
		}
		_, body, found := strings.Cut(out, "\n")
		if !found || body == "" {
			if all.String() != want {
				t.Fatalf("paged bytes=%d want=%d", all.Len(), len(want))
			}
			return
		}
		for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
			number, content, ok := strings.Cut(line, ": ")
			n, err := strconv.Atoi(number)
			if !ok || err != nil || n != offset {
				t.Fatalf("page has incorrect numbering: %q", number)
			}
			all.WriteString(content)
			offset++
		}
	}
	t.Fatal("paging did not terminate")
}

func TestReadOutputInvalidUTF8(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "implementer", ReadOutput: func(string) (string, error) { return strings.Repeat("\x80", 200<<10), nil }}
	out, denied := invokeTool(t, s, "read_output", map[string]any{"call_id": "gate-1-1"})
	if denied || len(out) > toolOutputLimit || !strings.HasPrefix(out, "gate-1-1: ") {
		t.Fatalf("invalid byte output: bytes=%d denied=%v", len(out), denied)
	}
}

func TestReadOutputGateOffsets(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "reviewer", ReadOutput: func(string) (string, error) { return "first\nsecond\n--- FAIL: last\n", nil }}
	out, denied := invokeTool(t, s, "read_output", map[string]any{"call_id": "gate-1-1", "offset": 2, "limit": 1})
	if denied || out != "gate-1-1: 3 lines, showing 2-2\n2: second\n" {
		t.Fatalf("offset/limit output=%q denied=%v", out, denied)
	}
	out, _ = invokeTool(t, s, "read_output", map[string]any{"call_id": "gate-1-1", "offset": 99})
	if out != "gate-1-1: 3 lines, showing 0-0\n" {
		t.Fatalf("out of range page=%q", out)
	}
}

func assertTruncatedText(t *testing.T, out, text string, limit int, atLeast bool) {
	kept := strings.Index(out, "\n[truncated ")
	if kept < 0 || len(out) > limit || !utf8.ValidString(out) {
		t.Fatalf("limit=%d length=%d kept=%d validUTF8=%v", limit, len(out), kept, utf8.ValidString(out))
	}
	count := len(text) - kept
	prefix := ""
	if atLeast {
		count++
		prefix = "at least "
	}
	want := text[:kept] + fmt.Sprintf("\n[truncated %s%d bytes]", prefix, count)
	if out != want {
		t.Fatalf("marker=%q want=%q", out[kept:], want[kept:])
	}
}
