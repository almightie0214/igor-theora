package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
