package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunTemporaryPaths(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"RunTempPaths", checkRunTempPaths},
		{"RunTempPathErrors", checkRunTempPathErrors},
		{"RunTempNoDirectionCheck", checkRunTempNoDirectionCheck},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkRunTempPaths(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "implementer", Worktree: t.TempDir(), TempDir: t.TempDir()}
	steps := []struct {
		name, path string
		args       map[string]any
		want       string
	}{
		{"write_file", "{tmp}/a/b.js", map[string]any{"content": "before\n"}, "ok"},
		{"read_file", "{tmp}/a/b.js", nil, "b.js: 1 lines, showing 1-1\n1: before\n"},
		{"list_dir", "{tmp}", nil, "a/"},
		{"list_dir", "{tmp}/a", nil, "b.js"},
		{"edit_file", "{tmp}/a/b.js", map[string]any{"old": "before", "new": "after"}, "b.js: 1 lines, showing 1-1\n1: after\n"},
		{"read_file", "{tmp}/a/b.js", nil, "1: after\n"},
		{"delete_file", "{tmp}/a/b.js", nil, "ok"},
		{"list_dir", "{tmp}/a", nil, ""},
	}
	for i, step := range steps {
		args := step.args
		if args == nil {
			args = map[string]any{}
		}
		args["path"] = step.path
		out, denied := invokeTool(t, s, step.name, args)
		if denied || !strings.HasSuffix(out, step.want) || step.want == "" && out != "" {
			t.Fatalf("step %d %s: %q denied=%v", i, step.name, out, denied)
		}
		if i == 0 {
			data, err := os.ReadFile(filepath.Join(s.TempDir, "a", "b.js"))
			if err != nil || string(data) != "before\n" {
				t.Fatalf("temp file=%q err=%v", data, err)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(s.TempDir, "a", "b.js")); !os.IsNotExist(err) {
		t.Fatalf("deleted temp file still exists: %v", err)
	}
	entries, err := os.ReadDir(s.Worktree)
	if err != nil || len(entries) != 0 {
		t.Fatalf("worktree changed: %v %v", entries, err)
	}
}

func checkRunTempPathErrors(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "implementer", Worktree: t.TempDir(), TempDir: t.TempDir()}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	toolDirectoryLink(t, outside, filepath.Join(s.TempDir, "link"))
	for _, path := range []string{"{tmp}/../x", "{tmp}/C:/x", "{tmp}//absolute", "{tmp}/.git/a", "{tmp}/.theora/a", "{tmp}/link/a"} {
		for _, name := range []string{"read_file", "list_dir", "write_file", "edit_file", "delete_file"} {
			args := ruleWriteArgs(name, path, "private", "bad")
			out, denied := invokeTool(t, s, name, args)
			if !denied {
				t.Fatalf("%s %q accepted: %q", name, path, out)
			}
		}
	}
	if out, denied := invokeTool(t, s, "list_dir", map[string]any{"path": "{tmp}/link"}); !denied {
		t.Fatalf("final directory link accepted: %q", out)
	}
	data, err := os.ReadFile(filepath.Join(outside, "a"))
	if err != nil || string(data) != "private" {
		t.Fatalf("external file changed: %q %v", data, err)
	}
	if err := os.Mkdir(filepath.Join(s.TempDir, "a"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.TempDir, "a", "b.js"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"implementer", "reviewer", "designer"} {
		other := s
		other.Role = role
		if role == "implementer" {
			other.TempDir = ""
		}
		out, denied := invokeTool(t, other, "read_file", map[string]any{"path": "{tmp}/a/b.js"})
		prefix := "tool_error:"
		if role == "designer" {
			prefix = "tool_denied:"
		}
		if denied != (role == "designer") || !strings.HasPrefix(out, prefix) {
			t.Fatalf("role=%s output=%q denied=%v", role, out, denied)
		}
	}
}

func checkRunTempNoDirectionCheck(t *testing.T) {
	t.Parallel()
	s, p, events := newRuleSpec(t,
		response(call("write_file", `{"path":"{tmp}/a.js","content":"temporary"}`),
			call("write_file", `{"path":"{tmp}/a_test.go","content":"package sample\nfunc TestA() {}\n"}`),
			call("edit_file", `{"path":"{tmp}/a_test.go","old":"TestA","new":"TestB"}`),
			call("delete_file", `{"path":"{tmp}/a_test.go"}`)),
		response(call("write_file", `{"path":"src/x.go","content":"package sample"}`)),
		response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.TempDir = filepath.Join(t.TempDir(), "run-temp")
	s.Allowed = []string{"allowed/"}
	s.AllowedPath = func(path string) bool { return strings.HasPrefix(path, "allowed/") }
	runRule(t, s)
	if len(ruleDirections(p.requests[1])) != 0 {
		t.Fatalf("temp write emitted direction check: %+v", p.requests[1].Items)
	}
	if len(events.notes) != 1 || events.notes[0].Rule != "allowed" || events.notes[0].Detail != "src/x.go" || len(ruleDirections(p.requests[2])) != 1 {
		t.Fatalf("worktree write missing direction check, or temp check emitted: %+v", events.notes)
	}
}
