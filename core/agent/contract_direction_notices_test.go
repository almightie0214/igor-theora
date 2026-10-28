package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDirectionNotices(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"RuleAllowedOutsidePath", checkRuleAllowedOutsidePath},
		{"RuleTestDeleted", checkRuleTestDeleted},
		{"RuleNoticesOnlyForImplementer", checkRuleNoticesOnlyForImplementer},
		{"RuleFailedWritesAndReadErrors", checkRuleFailedWritesAndReadErrors},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkRuleAllowedOutsidePath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, tool, path, detail string
		allowed, link, want      bool
	}{
		{"edit", "edit_file", "outside/file.txt", "outside/file.txt", true, false, true},
		{"write", "write_file", "outside/file.txt", "outside/file.txt", true, false, true},
		{"delete", "delete_file", "outside/file.txt", "outside/file.txt", true, false, true},
		{"internal link", "edit_file", "allowed/link/file.txt", "outside/file.txt", true, true, true},
		{"internal link delete", "delete_file", "allowed/link/file.txt", "outside/file.txt", true, true, true},
		{"empty allowed", "edit_file", "outside/file.txt", "outside/file.txt", false, false, false},
		{"allowed not touched", "edit_file", "allowed/untouched.txt", "allowed/untouched.txt", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			first := ruleCall(tc.tool, ruleWriteArgs(tc.tool, tc.path, "before", "after"))
			second := ruleCall("write_file", map[string]any{"path": "outside/second.txt", "content": "second"})
			s, p, events := newRuleSpec(t, response(first), response(second), response(call("submit", `{"summary":"done","tests_run":[]}`)))
			ruleFile(t, s, tc.detail, "before")
			if tc.link {
				if err := os.MkdirAll(filepath.Join(s.Worktree, "allowed"), 0755); err != nil {
					t.Fatal(err)
				}
				toolDirectoryLink(t, filepath.Join(s.Worktree, "outside"), filepath.Join(s.Worktree, "allowed", "link"))
			}
			if tc.allowed {
				s.Allowed = []string{"allowed/", "exact.txt"}
				s.AllowedPath = func(rel string) bool { return strings.HasPrefix(rel, "allowed/") || rel == "exact.txt" }
			}
			runRule(t, s)
			checkRuleAllowed(t, p, events, first, tc.detail, tc.want, tc.allowed)
			data, err := os.ReadFile(filepath.Join(s.Worktree, filepath.FromSlash(tc.detail)))
			if tc.tool == "delete_file" {
				if !os.IsNotExist(err) {
					t.Fatalf("delete did not execute: %v", err)
				}
			} else if err != nil || string(data) != "after" {
				t.Fatalf("write did not execute: %q %v", data, err)
			}
		})
	}
}

func checkRuleTestDeleted(t *testing.T) {
	t.Parallel()
	const base = "package sample\nfunc TestA() {}\n"
	for _, tc := range []struct {
		name, tool, path, before, old, next string
		names                               []string
	}{
		{"remove", "edit_file", "a_test.go", base, "func TestA() {}", "", []string{"TestA"}},
		{"rename", "edit_file", "a_test.go", base, "TestA", "TestA2", []string{"TestA"}},
		{"comment", "edit_file", "a_test.go", "package sample\n/* func TestFake() {} */\n", "func TestFake() {}", "", nil},
		{"raw string", "edit_file", "a_test.go", "package sample\nvar text = `func TestFake() {}`\n", "func TestFake() {}", "", nil},
		{"invalid after", "edit_file", "a_test.go", base, "func TestA() {}", "func", nil},
		{"invalid before", "write_file", "a_test.go", base + "func", "", "package sample\n", nil},
		{"not test file", "edit_file", "a.go", base, "func TestA() {}", "", nil},
		{"overwrite", "write_file", "a_test.go", base, "", "package sample\n", []string{"TestA"}},
		{"delete", "delete_file", "a_test.go", base, "", "", []string{"TestA"}},
		{"add only", "write_file", "a_test.go", base, "", base + "func TestB() {}\n", nil},
		{"benchmark and fuzz", "write_file", "a_test.go", "package sample\nfunc BenchmarkA() {}\nfunc FuzzA() {}\n", "", "package sample\n", []string{"BenchmarkA", "FuzzA"}},
		{"receiver", "delete_file", "a_test.go", "package sample\ntype T int\nfunc (T) TestA() {}\n", "", "", nil},
		{"new file", "write_file", "a_test.go", "", "", base, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			write := ruleCall(tc.tool, ruleWriteArgs(tc.tool, tc.path, tc.old, tc.next))
			s, p, events := newRuleSpec(t, response(write), response(call("submit", `{"summary":"done","tests_run":[]}`)))
			if tc.before != "" {
				ruleFile(t, s, tc.path, tc.before)
			}
			runRule(t, s)
			texts := ruleDirections(p.requests[1])
			if len(tc.names) == 0 {
				if len(texts) != 0 || len(events.notes) != 0 {
					t.Fatalf("unexpected notice: %v %+v", texts, events.notes)
				}
				return
			}
			if len(texts) != 1 || len(events.notes) != 1 {
				t.Fatalf("notices=%v %+v", texts, events.notes)
			}
			note := events.notes[0]
			if note.Rule != "test_deleted" || note.Detail != tc.path || !reflect.DeepEqual(note.Names, tc.names) || !strings.Contains(texts[0], tc.path) {
				t.Fatalf("note=%+v text=%v", note, texts)
			}
			for _, text := range []string{"TESTS.md에 있는 테스트의 삭제·개명은 Task가 명시적으로 요구할 때만 허용된다", "목록에 없는 테스트는 복원하지 않는다."} {
				if !strings.Contains(texts[0], text) {
					t.Fatalf("missing deletion rule %q: %v", text, texts)
				}
			}
			for _, name := range tc.names {
				if !strings.Contains(texts[0], name) {
					t.Fatalf("missing name %s: %v", name, texts)
				}
			}
		})
	}
}

func checkRuleNoticesOnlyForImplementer(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"implementer", "reviewer", "maestro", "briefer", "designer"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			write := ruleCall("delete_file", map[string]any{"path": "a_test.go"})
			s, p, events := newRuleSpec(t, response(write), response(ruleEnd(role)))
			s.Role, s.Allowed = role, []string{"allowed/"}
			s.AllowedPath = func(string) bool { return false }
			ruleFile(t, s, "a_test.go", "package sample\nfunc TestA() {}\n")
			runRule(t, s)
			texts := ruleDirections(p.requests[1])
			if role == "implementer" {
				if len(events.notes) != 2 || len(texts) != 1 || !strings.Contains(texts[0], "계획 경로 밖") || !strings.Contains(texts[0], "TestA") {
					t.Fatalf("notices=%+v texts=%v", events.notes, texts)
				}
			} else if len(events.notes) != 0 || len(texts) != 0 {
				t.Fatalf("role %s has notices", role)
			}
		})
	}
	t.Run("run does not inspect argv", testRuleRun)
	t.Run("run writes are not observed", testRuleRunWrites)
	t.Run("batch and deduplication", testRuleBatch)
}

func checkRuleFailedWritesAndReadErrors(t *testing.T) {
	t.Parallel()
	for _, write := range []codex.Item{
		call("delete_file", `{"path":"absent_test.go"}`),
		call("edit_file", `{"path":"a_test.go","old":"not found","new":""}`),
		call("edit_file", `{"path":"a_test.go","old":"TestA","new":"","extra":true}`),
		call("write_file", `{"path":"../a_test.go","content":"bad"}`),
	} {
		s, p, events := newRuleSpec(t, response(write), response(ruleEnd("implementer")))
		s.Allowed, s.AllowedPath = []string{"allowed/"}, func(string) bool { return false }
		ruleFile(t, s, "a_test.go", "package sample\nfunc TestA() {}\n")
		runRule(t, s)
		if len(events.notes) != 0 || len(ruleDirections(p.requests[1])) != 0 {
			t.Fatalf("failed write emitted notice: %+v", write)
		}
	}
	// A directory is a deterministic read failure even under elevated privileges.
	var log bytes.Buffer
	s, p, events := newRuleSpec(t, response(call("write_file", `{"path":"dir_test.go","content":"package sample"}`)), response(ruleEnd("implementer")))
	s.Logger = slog.New(slog.NewTextHandler(&log, nil))
	if err := os.Mkdir(filepath.Join(s.Worktree, "dir_test.go"), 0755); err != nil {
		t.Fatal(err)
	}
	runRule(t, s)
	if len(events.notes) != 0 || len(ruleDirections(p.requests[1])) != 0 || strings.Count(log.String(), "level=WARN") != 1 {
		t.Fatalf("notes=%+v logs=%s", events.notes, log.String())
	}
}

func ruleEnd(role string) codex.Item {
	switch role {
	case "reviewer":
		return call("submit_review", `{"verdict":"pass","findings":[],"summary":"ok","prior":[]}`)
	case "maestro", "briefer", "designer":
		return call("reply", `{"text":"ok"}`)
	default:
		return call("submit", `{"summary":"done","tests_run":[]}`)
	}
}

func ruleFile(t *testing.T, s Spec, path, content string) {
	full := filepath.Join(s.Worktree, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func testRuleBatch(t *testing.T) {
	t.Parallel()
	deleteA := ruleCall("delete_file", map[string]any{"path": "a_test.go"})
	deleteB := ruleCall("delete_file", map[string]any{"path": "b_test.go"})
	s, p, events := newRuleSpec(t, response(deleteA, deleteB), response(ruleCall("write_file", map[string]any{"path": "c_test.go", "content": "package sample\nfunc TestC() {}\n"})), response(ruleCall("delete_file", map[string]any{"path": "c_test.go"})), response(ruleEnd("implementer")))
	s.Allowed, s.AllowedPath = []string{"allowed/"}, func(string) bool { return false }
	ruleFile(t, s, "a_test.go", "package sample\nfunc TestA() {}\n")
	ruleFile(t, s, "b_test.go", "package sample\nfunc TestB() {}\n")
	runRule(t, s)
	if len(events.notes) != 2 {
		t.Fatalf("notes=%+v", events.notes)
	}
	for _, req := range p.requests[1:] {
		if len(ruleDirections(req)) != 1 {
			t.Fatalf("directions=%v", ruleDirections(req))
		}
	}
}

func ruleCall(name string, args map[string]any) codex.Item {
	raw, err := json.Marshal(args)
	if err != nil {
		panic(err)
	}
	return call(name, string(raw))
}

func testRuleRunWrites(t *testing.T) {
	t.Parallel()
	s, p, events := newRuleSpec(t, response(call("run", `{"argv":["go","run","main.go"]}`)), response(ruleEnd("implementer")))
	s.Allowed, s.AllowedPath = []string{"allowed/"}, func(string) bool { return false }
	s.RunAllow = [][]string{{"go", "run"}}
	s.executor = &scriptedExecutor{run: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
		if err := os.Remove(filepath.Join(s.Worktree, "a_test.go")); err != nil {
			return gate.CommandResult{}, err
		}
		return gate.CommandResult{}, os.WriteFile(filepath.Join(s.Worktree, "outside.txt"), []byte("written"), 0644)
	}}
	ruleFile(t, s, "a_test.go", "package main\nfunc TestA() {}\n")
	ruleFile(t, s, "main.go", "package main\nimport \"os\"\nfunc main() { if err := os.Remove(\"a_test.go\"); err != nil { panic(err) }; if err := os.WriteFile(\"outside.txt\", []byte(\"written\"), 0644); err != nil { panic(err) } }\n")
	runRule(t, s)
	if len(events.notes) != 0 || len(ruleDirections(p.requests[1])) != 0 {
		t.Fatalf("run emitted notices: %+v", events.notes)
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "a_test.go")); !os.IsNotExist(err) {
		t.Fatalf("run did not delete test file: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(s.Worktree, "outside.txt"))
	if err != nil || string(data) != "written" {
		t.Fatalf("run did not write file: %q %v", data, err)
	}
}

func testRuleRun(t *testing.T) {
	t.Parallel()
	for _, argv := range [][]string{{"go", "version"}, {"go", "test", "./..."}, {"git", "diff"}, {"write_file", "outside.txt"}, {"delete_file", "a_test.go"}} {
		s, p, events := newRuleSpec(t, response(ruleCall("run", map[string]any{"argv": argv})), response(ruleEnd("implementer")))
		s.Allowed, s.AllowedPath = []string{"allowed/"}, func(string) bool { return false }
		if reflect.DeepEqual(argv, []string{"go", "version"}) {
			s.RunAllow = [][]string{{"go", "version"}}
			s.executor = &scriptedExecutor{run: func(context.Context, string, []string, gate.Options) (gate.CommandResult, error) {
				return gate.CommandResult{}, nil
			}}
		}
		runRule(t, s)
		if len(events.notes) != 0 || len(ruleDirections(p.requests[1])) != 0 {
			t.Fatalf("run argv=%v emitted notice", argv)
		}
	}
}

func checkRuleAllowed(t *testing.T, p *queuedProvider, events *ruleEvents, first codex.Item, detail string, want, allowed bool) {
	texts := ruleDirections(p.requests[1])
	if (len(texts) == 1) != want {
		t.Fatalf("directions=%v want=%v", texts, want)
	}
	if want {
		last := p.requests[1].Items[len(p.requests[1].Items)-1]
		if last.Role != "user" || last.Text != texts[0] {
			t.Fatalf("last message=%+v", last)
		}
		for _, check := range []struct {
			text string
			want bool
		}{{detail, true}, {"allowed/, exact.txt", true}, {"record_decision", true}, {"되돌려라", false}, {"범위를 넓히지 마라", false}} {
			if strings.Contains(last.Text, check.text) != check.want {
				t.Fatalf("text %q want=%t in %+v", check.text, check.want, last)
			}
		}
	}
	wantCount := 0
	if allowed {
		wantCount = 1
	} // The second write is outside, even if the first was inside.
	if len(events.notes) != wantCount || len(ruleDirections(p.requests[2])) != wantCount {
		t.Fatalf("notes=%+v directions=%v", events.notes, ruleDirections(p.requests[2]))
	}
	if want && (events.notes[0].Rule != "allowed" || events.notes[0].Detail != detail || len(events.notes[0].Names) != 0) {
		t.Fatalf("note=%+v", events.notes[0])
	}
	if events.calls[0].Arguments != first.Arguments {
		t.Fatalf("original arguments changed: %+v", events.calls[0])
	}
}
