package agent

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestFileTools(t *testing.T) {
	t.Run("text operations", checkTextFiles)
	t.Run("authorized git reads and errors", checkGitReads)
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"FileToolRejectsBinaryAndBadArguments", checkFileToolRejectsBinaryAndBadArguments},
		{"EditFileRequiresExactlyOneMatch", checkEditFileRequiresExactlyOneMatch},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkFileToolRejectsBinaryAndBadArguments(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir()}
	if err := os.WriteFile(filepath.Join(spec.Worktree, "binary"), []byte{'a', 0, 'b'}, 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"read_file", "edit_file"} {
		args := map[string]any{"path": "binary"}
		if name == "edit_file" {
			args["old"] = "a"
			args["new"] = "c"
		}
		out, denied := invokeTool(t, spec, name, args)
		if denied || !strings.Contains(out, "tool_error: binary") {
			t.Fatalf("%s: %q %v", name, out, denied)
		}
	}
	for _, args := range []map[string]any{{"path": "binary", "limit": 2001}, {"path": "binary", "offset": -1}} {
		out, denied := invokeTool(t, spec, "read_file", args)
		if denied || !strings.HasPrefix(out, "tool_error: ") {
			t.Fatal(out)
		}
	}
	out, denied := invokeTool(t, spec, "delete_file", map[string]any{"path": "."})
	if denied || !strings.Contains(out, "tool_error: delete_file requires a regular file") {
		t.Fatal(out)
	}
}

func checkEditFileRequiresExactlyOneMatch(t *testing.T) {
	t.Parallel()
	spec := Spec{Role: "implementer", Worktree: t.TempDir()}
	for _, content := range []string{"none", "old old", "old"} {
		if err := os.WriteFile(filepath.Join(spec.Worktree, "file.txt"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		out, denied := invokeTool(t, spec, "edit_file", map[string]any{"path": "file.txt", "old": "old", "new": "new"})
		if denied || strings.HasPrefix(out, "tool_error: ") != (content != "old") {
			t.Fatalf("content=%q denied=%v output=%s", content, denied, out)
		}
		actual, err := os.ReadFile(filepath.Join(spec.Worktree, "file.txt"))
		if err != nil {
			t.Fatal(err)
		}
		want := content
		if content == "old" {
			want = "new"
		}
		if string(actual) != want {
			t.Fatalf("got %q want %q", actual, want)
		}
	}
}

func checkTextFiles(t *testing.T) {
	e := &scriptedExecutor{git: func(argv []string) (string, error) {
		if slices.Contains(argv, "--ignored") {
			return "ignore.txt\x00", nil
		}
		if slices.Contains(argv, "ls-files") {
			return "sub/a.txt\x00ignore.txt\x00", nil
		}
		if slices.Contains(argv, "diff") {
			return "-before\n+after\n", nil
		}
		return "", errors.New("bad git arguments")
	}}
	s := Spec{Role: "implementer", Worktree: t.TempDir(), BaseCommit: "base", CandidateCommit: "candidate", executor: e}
	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"write_file", map[string]any{"path": "sub/a.txt", "content": "before\nneedle\n"}, "ok"},
		{"write_file", map[string]any{"path": "ignore.txt", "content": "needle secret"}, "ok"},
		{"read_file", map[string]any{"path": "sub/a.txt", "offset": 2, "limit": 1}, "sub/a.txt: 2 lines, showing 2-2\n2: needle\n"},
		{"list_dir", map[string]any{"path": "sub"}, "a.txt"},
		{"search", map[string]any{"pattern": "needle", "glob": "*.txt"}, "sub/a.txt:2:needle\n"},
		{"diff", map[string]any{}, "-before\n+after\n"},
		{"delete_file", map[string]any{"path": "sub/a.txt"}, "ok"},
	} {
		current := s
		if tc.name == "diff" {
			current.Role = "reviewer"
		}
		out, denied := invokeTool(t, current, tc.name, tc.args)
		if denied || out != tc.want {
			t.Fatalf("%s: %q denied=%t", tc.name, out, denied)
		}
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "sub", "a.txt")); !os.IsNotExist(err) {
		t.Fatal("delete did not remove file", err)
	}
	if len(e.gitCalls) != 3 || !reflect.DeepEqual(e.gitCalls[2], []string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--end-of-options", "base..candidate", "--"}) {
		t.Fatal(e.gitCalls)
	}
}

func checkGitReads(t *testing.T) {
	e := &scriptedExecutor{git: func([]string) (string, error) { return "", errors.New("read failed") }}
	s := Spec{Role: "reviewer", Worktree: t.TempDir(), BaseCommit: "base", CandidateCommit: "candidate", DiffRanges: []DiffRange{{"old", "new"}}, executor: e}
	for _, tc := range []struct {
		from, to string
		executed bool
	}{
		{"base", "", true}, {"unlisted", "", false}, {"old", "new", true}, {"base", "new", false},
	} {
		before := len(e.gitCalls)
		out, denied := invokeTool(t, s, "diff", map[string]any{"from": tc.from, "to": tc.to})
		if denied || !strings.HasPrefix(out, "tool_error:") || (len(e.gitCalls) > before) != tc.executed {
			t.Fatalf("%+v: %q calls=%v", tc, out, e.gitCalls)
		}
	}
	out, denied := invokeTool(t, s, "search", map[string]any{"pattern": "needle"})
	if denied || !strings.Contains(out, "read failed") {
		t.Fatalf("search failure=%q denied=%t", out, denied)
	}
}
