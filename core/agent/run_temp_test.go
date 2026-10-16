package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunTempPaths(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "implementer", Worktree: t.TempDir(), TempDir: t.TempDir()}
	toolGit(t, s.Worktree, "init", "-q")
	steps := []struct {
		name, path string
		args       map[string]any
		want       string
	}{
		{"write_file", "{tmp}/a/b.js", map[string]any{"content": "before\n"}, "ok"},
		{"read_file", "{tmp}/a/b.js", nil, "b.js: 1 lines, showing 1-1\n1: before\n"},
		{"list_dir", "{tmp}", nil, "a/"},
		{"list_dir", "{tmp}/a", nil, "b.js"},
		{"edit_file", "{tmp}/a/b.js", map[string]any{"old": "before", "new": "after"}, "ok"},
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
	if status := toolGit(t, s.Worktree, "status", "--porcelain", "--untracked-files=all"); status != "" {
		t.Fatalf("worktree changed: %s", status)
	}
}

func TestRunTempOrdinaryPaths(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "implementer", Worktree: t.TempDir(), TempDir: t.TempDir()}
	for _, path := range []string{"{tmp}x/a", "{TMP}/a"} {
		out, denied := invokeTool(t, s, "write_file", map[string]any{"path": path, "content": "worktree"})
		data, err := os.ReadFile(filepath.Join(s.Worktree, filepath.FromSlash(path)))
		if denied || out != "ok" || err != nil || string(data) != "worktree" {
			t.Fatalf("ordinary path %q: %q %q %v", path, out, data, err)
		}
	}
}

func TestRunTempPathErrors(t *testing.T) {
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
	for _, role := range []string{"implementer", "reviewer", "designer", "retro", "maestro"} {
		other := s
		other.Role = role
		if role == "implementer" {
			other.TempDir = ""
		}
		out, denied := invokeTool(t, other, "read_file", map[string]any{"path": "{tmp}/a/b.js"})
		if denied || !strings.HasPrefix(out, "tool_error:") {
			t.Fatalf("role=%s output=%q denied=%v", role, out, denied)
		}
	}
}

func TestRunTempArgv(t *testing.T) {
	t.Parallel()
	const source = "package main\nimport (\"fmt\"; \"os\"; \"strings\")\nfunc main() { fmt.Print(strings.Join(os.Args[1:], \"\\n\")) }\n"
	argv := []string{"go", "run", "{tmp}/main.go", "{tmp}", "{tmp}/a/b", "{tmp}x/a", "{TMP}/a", "--out={tmp}/a"}
	write := ruleCall("write_file", map[string]any{"path": "{tmp}/main.go", "content": source})
	run := ruleCall("run", map[string]any{"argv": argv})
	s, p, events := newRuleSpec(t, response(write), response(run), response(call("submit", `{"summary":"done","tests_run":[]}`)))
	s.TempDir = filepath.Join(t.TempDir(), "run temp")
	// Matching the unexpanded argv proves run_allow is checked first.
	s.RunAllow = [][]string{argv}
	runRule(t, s)
	out := p.requests[2].Items[len(p.requests[2].Items)-1].Output
	want := s.TempDir + "\n" + s.TempDir + "/a/b\n{tmp}x/a\n{TMP}/a\n--out={tmp}/a\n[exit 0]"
	if out != want {
		t.Fatalf("program output=%q want=%q", out, want)
	}
	if len(events.calls) != 3 || events.calls[1].Arguments != run.Arguments || argv[2] != "{tmp}/main.go" {
		t.Fatalf("original argv changed: calls=%+v argv=%v", events.calls, argv)
	}
	if status := toolGit(t, s.Worktree, "status", "--porcelain", "--untracked-files=all"); status != "" {
		t.Fatalf("worktree changed: %s", status)
	}
	if _, err := os.Stat(s.TempDir); !os.IsNotExist(err) {
		t.Fatalf("temp remains after Run: %v", err)
	}
}

func TestRunTempArgvErrors(t *testing.T) {
	t.Parallel()
	s := Spec{Role: "implementer", Worktree: t.TempDir(), RunAllow: [][]string{{"go"}}}
	out, denied := invokeTool(t, s, "run", map[string]any{"argv": []string{"go", "run", "{tmp}/main.go"}})
	if denied || !strings.HasPrefix(out, "tool_error: run temp directory is unavailable") {
		t.Fatalf("missing temp output=%q denied=%v", out, denied)
	}
	out, denied = invokeTool(t, s, "run", map[string]any{"argv": []string{"not-allowed", "{tmp}/main.go"}})
	if !denied || out != "tool_denied: argv does not match run_allow" {
		t.Fatalf("allowlist output=%q denied=%v", out, denied)
	}
}

func TestRunTempNoDirectionCheck(t *testing.T) {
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

func TestRunTempToolDescriptions(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"implementer", "reviewer", "designer", "retro", "maestro", "curator"} {
		for _, tool := range toolSpecs(role) {
			want := false
			switch tool.Name {
			case "read_file", "list_dir", "write_file", "edit_file", "delete_file", "run":
				want = role == "implementer"
			}
			if strings.Contains(tool.Description, "{tmp}") != want {
				t.Fatalf("role=%s tool=%s description=%q", role, tool.Name, tool.Description)
			}
		}
	}
}

func TestRunToolUsesTempDir(t *testing.T) {
	t.Parallel()
	for _, exit := range []string{"0", "7"} {
		t.Run(exit, func(t *testing.T) {
			t.Parallel()
			argv := []string{os.Args[0], "-test.run=^TestRunTempProcess$", "--", exit}
			args, err := json.Marshal(map[string]any{"argv": argv})
			if err != nil {
				t.Fatal(err)
			}
			s, p := testSpec(t, response(call("run", string(args))), response(call("submit", `{"summary":"done","tests_run":[]}`)))
			s.TempDir = filepath.Join(t.TempDir(), "run-temp")
			s.RunAllow = [][]string{argv}
			p.before = func() {
				if info, err := os.Stat(s.TempDir); err != nil || !info.IsDir() {
					t.Fatalf("agent temp absent during Run: %v", err)
				}
				if len(p.requests) == 2 {
					want, _ := json.Marshal(map[string]string{"TMP": s.TempDir, "TEMP": s.TempDir, "TMPDIR": s.TempDir})
					out := p.requests[1].Items[len(p.requests[1].Items)-1].Output
					env, tail, found := strings.Cut(out, "\n\n")
					if !found || env != string(want) || !strings.HasPrefix(tail, "[exit "+exit+"]") {
						t.Fatalf("child env and exit output=%q want env=%s", out, want)
					}
					if exit == "0" && tail != "[exit 0]" || exit == "7" && !strings.Contains(tail, "exit status 7") {
						t.Fatalf("unexpected child exit result: %q", tail)
					}
					if data, err := os.ReadFile(filepath.Join(s.TempDir, "child.txt")); err != nil || string(data) != "temporary" {
						t.Fatalf("child file=%q error=%v", data, err)
					}
				}
			}
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "submit" || len(p.requests) != 2 {
				t.Fatalf("result=%+v err=%v requests=%d", r, err, len(p.requests))
			}
			if _, err := os.Stat(s.TempDir); !os.IsNotExist(err) {
				t.Fatalf("agent temp remains after Run: %v", err)
			}
		})
	}
}

func TestRunTempProcess(t *testing.T) {
	for i, arg := range os.Args {
		if arg != "--" || i+1 >= len(os.Args) {
			continue
		}
		env := map[string]string{}
		for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
			env[key] = os.Getenv(key)
		}
		if err := os.WriteFile(filepath.Join(env["TMP"], "child.txt"), []byte("temporary"), 0600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(9)
		}
		if err := json.NewEncoder(os.Stdout).Encode(env); err != nil {
			os.Exit(9)
		}
		if os.Args[i+1] == "7" {
			os.Exit(7)
		}
		os.Exit(0)
	}
}

func TestAgentRunTempFailurePaths(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"invalid", "provider", "canceled", "creation"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			s, p := testSpec(t)
			s.TempDir = filepath.Join(t.TempDir(), "run-temp")
			ctx := context.Background()
			switch mode {
			case "invalid":
				s.Role = "invalid"
			case "provider":
				p.err = errors.New("provider failed")
			case "canceled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "creation":
				if err := os.WriteFile(s.TempDir, []byte("block creation"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := Run(ctx, s)
			if err == nil {
				t.Fatal("expected run error")
			}
			if mode == "creation" {
				var failure *RunError
				if !errors.As(err, &failure) || failure.Failure != "internal_error" || !strings.Contains(err.Error(), "create agent run temp") || len(p.requests) != 0 {
					t.Fatalf("creation error=%v requests=%d", err, len(p.requests))
				}
				return
			}
			if _, err := os.Stat(s.TempDir); !os.IsNotExist(err) {
				t.Fatalf("agent temp remains after %s: %v", mode, err)
			}
		})
	}
}
