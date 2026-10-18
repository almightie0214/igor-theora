package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

type ruleEvents struct {
	notes []ruleNotice
	calls []codex.Item
}

func newRuleSpec(t *testing.T, replies ...codex.Response) (Spec, *queuedProvider, *ruleEvents) {
	s, p := testSpec(t, replies...)
	toolGit(t, s.Worktree, "init", "-q")
	events := &ruleEvents{}
	s.Sink = func(kind string, raw json.RawMessage) error {
		switch kind {
		case Note:
			var value struct{ Watch ruleNotice }
			if err := json.Unmarshal(raw, &value); err != nil {
				return err
			}
			if value.Watch.Rule != "" {
				events.notes = append(events.notes, value.Watch)
			}
		case ToolCall:
			var value codex.Item
			if err := json.Unmarshal(raw, &value); err != nil {
				return err
			}
			events.calls = append(events.calls, value)
		}
		return nil
	}
	return s, p, events
}

func ruleCall(name string, args map[string]any) codex.Item {
	raw, err := json.Marshal(args)
	if err != nil {
		panic(err)
	}
	return call(name, string(raw))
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

func ruleDirections(req codex.Request) []string {
	var texts []string
	for _, item := range req.Items {
		if item.Role == "user" && strings.HasPrefix(item.Text, "# Direction check\n\n") {
			texts = append(texts, item.Text)
		}
	}
	return texts
}

func runRule(t *testing.T, s Spec) Result {
	r, err := Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDirectionCheckCarriesHandling(t *testing.T) {
	t.Parallel()
	for _, rule := range []string{"allowed", "test_deleted"} {
		t.Run(rule, func(t *testing.T) {
			t.Parallel()
			write := ruleCall("write_file", map[string]any{"path": "outside.txt", "content": "written"})
			if rule == "test_deleted" {
				write = ruleCall("delete_file", map[string]any{"path": "a_test.go"})
			}
			s, p, events := newRuleSpec(t, response(write), response(ruleEnd("implementer")))
			if rule == "allowed" {
				s.Allowed, s.AllowedPath = []string{"allowed/"}, func(string) bool { return false }
			} else {
				ruleFile(t, s, "a_test.go", "package sample\nfunc TestA() {}\n")
			}
			result := runRule(t, s)
			if result.Submit == nil || len(events.notes) != 1 || events.notes[0].Rule != rule {
				t.Fatalf("result=%+v notes=%+v", result, events.notes)
			}
			texts := ruleDirections(p.requests[1])
			if len(texts) != 1 {
				t.Fatalf("directions=%v", texts)
			}
			for _, text := range []string{
				"finding이 아니며 dispositions에 넣지 않는다",
				"notes는 reviewer에게 가지 않는다",
				"명세의 실제 모순이 아니면 멈추거나 ask_user를 부르지 않고 계속한다",
			} {
				if !strings.Contains(texts[0], text) {
					t.Errorf("direction check lacks %q: %s", text, texts[0])
				}
			}
		})
	}
}

func TestRuleAllowedOutsidePath(t *testing.T) {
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

func checkRuleAllowed(t *testing.T, p *queuedProvider, events *ruleEvents, first codex.Item, detail string, want, allowed bool) {
	texts := ruleDirections(p.requests[1])
	if (len(texts) == 1) != want {
		t.Fatalf("directions=%v want=%v", texts, want)
	}
	if want {
		last := p.requests[1].Items[len(p.requests[1].Items)-1]
		if last.Role != "user" || last.Text != texts[0] || !strings.Contains(last.Text, detail) || !strings.Contains(last.Text, "allowed/, exact.txt") {
			t.Fatalf("last message=%+v", last)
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

func ruleWriteArgs(tool, path, old, next string) map[string]any {
	args := map[string]any{"path": path}
	switch tool {
	case "edit_file":
		args["old"], args["new"] = old, next
	case "write_file":
		args["content"] = next
	}
	return args
}

func TestRuleTestDeleted(t *testing.T) {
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

func TestRuleNoticesOnlyForImplementer(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"implementer", "reviewer", "maestro", "briefer", "designer"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			write := ruleCall("delete_file", map[string]any{"path": "a_test.go"})
			s, p, events := newRuleSpec(t, response(write), response(ruleEnd(role)))
			s.Role, s.Allowed = role, []string{"allowed/"}
			s.AllowedPath = func(string) bool { return false }
			ruleFile(t, s, "a_test.go", "package sample\nfunc TestA() {}\n")
			runRule(t, s) // No role configuration is needed.
			texts := ruleDirections(p.requests[1])
			if role == "implementer" {
				if len(events.notes) != 2 || len(texts) != 1 || !strings.Contains(texts[0], "허용 경로 밖") || !strings.Contains(texts[0], "TestA") {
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

func testRuleRun(t *testing.T) {
	t.Parallel()
	for _, argv := range [][]string{{"go", "version"}, {"go", "test", "./..."}, {"git", "diff"}, {"write_file", "outside.txt"}, {"delete_file", "a_test.go"}} {
		s, p, events := newRuleSpec(t, response(ruleCall("run", map[string]any{"argv": argv})), response(ruleEnd("implementer")))
		s.Allowed, s.AllowedPath = []string{"allowed/"}, func(string) bool { return false }
		if reflect.DeepEqual(argv, []string{"go", "version"}) {
			s.RunAllow = [][]string{{"go", "version"}}
		}
		runRule(t, s)
		if len(events.notes) != 0 || len(ruleDirections(p.requests[1])) != 0 {
			t.Fatalf("run argv=%v emitted notice", argv)
		}
	}
}

func testRuleRunWrites(t *testing.T) {
	t.Parallel()
	s, p, events := newRuleSpec(t, response(call("run", `{"argv":["go","run","main.go"]}`)), response(ruleEnd("implementer")))
	s.Allowed, s.AllowedPath = []string{"allowed/"}, func(string) bool { return false }
	s.RunAllow = [][]string{{"go", "run"}}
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

func TestRuleFailedWritesAndReadErrors(t *testing.T) {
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

func TestRuleNoteSinkFailureStopsRun(t *testing.T) {
	t.Parallel()
	s, p, _ := newRuleSpec(t, response(call("write_file", `{"path":"outside.txt","content":"written"}`)), response(ruleEnd("implementer")))
	s.Allowed, s.AllowedPath = []string{"allowed/"}, func(string) bool { return false }
	failure := errors.New("note store failed")
	s.Sink = func(kind string, _ json.RawMessage) error {
		if kind == Note {
			return failure
		}
		return nil
	}
	_, err := Run(context.Background(), s)
	if !errors.Is(err, failure) || len(p.requests) != 1 {
		t.Fatalf("error=%v requests=%d", err, len(p.requests))
	}
	data, err := os.ReadFile(filepath.Join(s.Worktree, "outside.txt"))
	if err != nil || string(data) != "written" {
		t.Fatalf("write=%q %v", data, err)
	}
}
