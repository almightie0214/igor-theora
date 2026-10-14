package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

type draftRecorder struct {
	designs []string
	goals   []json.RawMessage
	out     string
	err     error
}

func (d *draftRecorder) SaveDraft(design string, goal json.RawMessage) (string, error) {
	d.designs = append(d.designs, design)
	d.goals = append(d.goals, append(json.RawMessage(nil), goal...))
	return d.out, d.err
}

func (d *draftRecorder) UpdateCard(id, status, reason string, body *string) (string, error) {
	return d.out, d.err
}

func TestDesignerToolSchemas(t *testing.T) {
	t.Parallel()
	for _, withSkill := range []bool{false, true} {
		s := Spec{Role: "designer"}
		want := []string{"read_file", "list_dir", "search", "save_draft", "update_card", "reply"}
		if withSkill {
			s.Skills = []Skill{{Name: "brainstorm", Description: "Explore", Body: "Ask"}}
			want = append(want, "skill")
		}
		tools := specTools(s)
		var names []string
		for _, tool := range tools {
			names = append(names, tool.Name)
			if tool.Name == "save_draft" {
				var schema struct {
					Properties           map[string]struct{ Type string }
					Required             []string
					AdditionalProperties bool
				}
				if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
					t.Fatal(err)
				}
				if len(schema.Properties) != 2 || schema.Properties["design"].Type != "string" || schema.Properties["goal"].Type != "object" || !reflect.DeepEqual(schema.Required, []string{"design", "goal"}) || schema.AdditionalProperties {
					t.Fatalf("save_draft schema=%s", tool.Parameters)
				}
			}
		}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("tools=%v want=%v", names, want)
		}
	}
}

func TestDesignerSaveDraftCall(t *testing.T) {
	t.Parallel()
	const design = "# 초안\n\n내용 그대로.\n"
	const goal = `{ "id": "draft", "tasks": [], "extra": {"n": 1} }`
	for _, tc := range []struct {
		name, out, want string
		err             error
	}{
		{"saved", "saved revision 3: draft tasks 1 edges 0\nwarning: same id", "saved revision 3: draft tasks 1 edges 0\nwarning: same id", nil},
		{"error", "ignored", "tool_error: invalid card: missing tasks", errors.New("invalid card: missing tasks")},
		{"empty result", "", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, err := json.Marshal(design)
			if err != nil {
				t.Fatal(err)
			}
			s, p := testSpec(t, response(call("save_draft", `{"design":`+string(text)+`,"goal":`+goal+`}`)), response(call("reply", `{"text":"done"}`)))
			d := &draftRecorder{out: tc.out, err: tc.err}
			s.Role, s.Design = "designer", d
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "reply" || len(p.requests) != 2 {
				t.Fatalf("result=%+v err=%v requests=%d", r, err, len(p.requests))
			}
			if !reflect.DeepEqual(d.designs, []string{design}) || len(d.goals) != 1 || string(d.goals[0]) != goal {
				t.Fatalf("designs=%q goals=%q", d.designs, d.goals)
			}
			if got := skillOutput(t, p.requests[1].Items, "save_draft"); got != tc.want {
				t.Fatalf("tool output=%q want=%q", got, tc.want)
			}
		})
	}
	t.Run("invalid arguments", testDesignerInvalidDraft)
	t.Run("unavailable actions", func(t *testing.T) {
		s, p := testSpec(t, response(call("save_draft", `{"design":"text","goal":{}}`)), response(call("reply", `{"text":"done"}`)))
		s.Role = "designer"
		if _, err := Run(context.Background(), s); err != nil {
			t.Fatal(err)
		}
		if got := skillOutput(t, p.requests[1].Items, "save_draft"); got != "tool_error: design actions unavailable" {
			t.Fatal(got)
		}
	})
}

func testDesignerInvalidDraft(t *testing.T) {
	for _, args := range []string{
		`{"design":"text","goal":[]}`, `{"design":"text","goal":"card"}`,
		`{"design":"text","goal":1}`, `{"design":"text","goal":true}`,
		`{"design":"text","goal":null}`, `{"design":"text"}`,
		`{"goal":{}}`, `{"design":null,"goal":{}}`, `{"design":1,"goal":{}}`,
		`{"design":"text","goal":{},"unknown":true}`, `[]`, `null`, `{} {}`,
	} {
		t.Run(args, func(t *testing.T) {
			s, p := testSpec(t, response(call("save_draft", args)), response(call("reply", `{"text":"done"}`)))
			d := &draftRecorder{}
			s.Role, s.Design = "designer", d
			if _, err := Run(context.Background(), s); err != nil {
				t.Fatal(err)
			}
			if len(d.goals) != 0 || len(p.requests) != 2 {
				t.Fatalf("calls=%q requests=%d", d.goals, len(p.requests))
			}
			if got := skillOutput(t, p.requests[1].Items, "save_draft"); !strings.HasPrefix(got, "tool_error:") {
				t.Fatal(got)
			}
		})
	}
}

func TestDesignerDraftAction(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"register", "delete", ""} {
		t.Run(action, func(t *testing.T) {
			args := `{"text":"답"}`
			if action != "" {
				args = `{"text":"답","draft_action":{"action":"` + action + `","revision":3,"goal":"draft"}}`
			}
			s, _ := testSpec(t, response(call("reply", args)))
			s.Role = "designer"
			r, err := Run(context.Background(), s)
			if err != nil || r.Maestro == nil || r.Maestro.Text != "답" {
				t.Fatal(r, err)
			}
			if action == "" {
				if r.Maestro.DraftAction != nil {
					t.Fatal(r.Maestro)
				}
			} else if !reflect.DeepEqual(r.Maestro.DraftAction, &DraftAction{Action: action, Revision: 3, Goal: "draft"}) {
				t.Fatal(r.Maestro)
			}
		})
	}
	for _, proposal := range []string{
		`null`, `[]`, `"register"`, `true`, `1`, `{}`,
		`{"action":"other","revision":1,"goal":"draft"}`,
		`{"action":1,"revision":1,"goal":"draft"}`,
		`{"action":"register","revision":0,"goal":"draft"}`,
		`{"action":"register","revision":-1,"goal":"draft"}`,
		`{"action":"register","revision":1.5,"goal":"draft"}`,
		`{"action":"register","revision":"1","goal":"draft"}`,
		`{"action":"register","revision":null,"goal":"draft"}`,
		`{"action":"register","revision":9223372036854775808,"goal":"draft"}`,
		`{"action":"register","revision":1,"goal":" "}`,
		`{"action":"register","revision":1,"goal":"bad id"}`,
		`{"action":"register","revision":1,"goal":1}`,
		`{"action":"register","revision":1,"goal":null}`,
		`{"action":"delete","revision":1}`,
		`{"action":"delete","revision":1,"goal":"draft","extra":true}`,
	} {
		t.Run(proposal, func(t *testing.T) {
			s, p := testSpec(t, response(call("reply", `{"text":"bad","draft_action":`+proposal+`}`)), response(call("reply", `{"text":"valid"}`)))
			s.Role = "designer"
			r, err := Run(context.Background(), s)
			if err != nil || r.Maestro.Text != "valid" || r.Maestro.DraftAction != nil || len(p.requests) != 2 {
				t.Fatal(r, err)
			}
			if out := skillOutput(t, p.requests[1].Items, "reply"); !strings.HasPrefix(out, "tool_error:") {
				t.Fatal(out)
			}
		})
	}
}

func TestDesignerReplyEndsRun(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("reply", `{"text":"답 그대로\n다음 단계"}`), call("save_draft", `{"design":"ignored","goal":{}}`)))
	d := &draftRecorder{}
	s.Role, s.Design = "designer", d
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "reply" || r.Maestro == nil || r.Maestro.Action != "reply" || r.Maestro.Text != "답 그대로\n다음 단계" || len(p.requests) != 1 || len(d.goals) != 0 {
		t.Fatalf("result=%+v err=%v requests=%d calls=%q", r, err, len(p.requests), d.goals)
	}
	for _, item := range r.Conversation.Items {
		if item.Name == "save_draft" {
			t.Fatal("retained ignored call")
		}
	}
	for _, args := range []string{`{}`, `{"text":null}`, `{"text":1}`, `{"text":" "}`, `{"text":"answer","extra":true}`} {
		t.Run(args, func(t *testing.T) {
			s, p := testSpec(t, response(call("reply", args)), response(call("reply", `{"text":"valid"}`)))
			s.Role = "designer"
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "reply" || r.Maestro.Text != "valid" || len(p.requests) != 2 {
				t.Fatal(r, err)
			}
			if got := skillOutput(t, p.requests[1].Items, "reply"); !strings.HasPrefix(got, "tool_error:") {
				t.Fatal(got)
			}
		})
	}
}

func TestDesignerDeniesWriteTools(t *testing.T) {
	t.Parallel()
	calls := []codex.Item{
		call("write_file", `{"path":"new","content":"bad"}`),
		call("edit_file", `{"path":"file","old":"original","new":"bad"}`),
		call("delete_file", `{"path":"file"}`),
		call("run", `{"argv":["go","version"]}`),
		call("read_output", `{"call_id":"other"}`),
		call("submit", `{"summary":"bad","tests_run":[]}`),
		call("add_goal", `{"goal":{}}`),
	}
	reads := []codex.Item{call("read_file", `{"path":"file"}`), call("list_dir", `{"path":"."}`), call("search", `{"pattern":"original"}`)}
	s, p := testSpec(t, response(append(reads, calls...)...), response(call("reply", `{"text":"done"}`)))
	s.Role = "designer"
	toolGit(t, s.Worktree, "init")
	putSkillText(t, filepath.Join(s.Worktree, "file"), "original\n")
	s.RunAllow = [][]string{{"go"}}
	s.ReadOutput = func(string) (string, error) { t.Fatal("read_output invoked"); return "", nil }
	if _, err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	for _, c := range calls {
		if toolAvailable("designer", c.Name) {
			t.Fatalf("available %s", c.Name)
		}
		if got := skillOutput(t, p.requests[1].Items, c.CallID); got != "unknown tool: "+c.Name {
			t.Fatal(got)
		}
	}
	for _, c := range reads {
		if got := skillOutput(t, p.requests[1].Items, c.CallID); !strings.Contains(got, map[string]string{"read_file": "original", "list_dir": "file", "search": "original"}[c.Name]) {
			t.Fatal(c.Name, got)
		}
	}
	data, err := os.ReadFile(filepath.Join(s.Worktree, "file"))
	if err != nil || string(data) != "original\n" {
		t.Fatalf("file=%q err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(s.Worktree, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("new file: %v", err)
	}
}

func TestDesignerInstructionsBlocks(t *testing.T) {
	t.Parallel()
	s, p := skillRunSpec(t, "designer", response(call("skill", `{"name":"brainstorm"}`)), response(call("reply", `{"text":"done"}`)))
	contract := s.Instructions
	const repository = "# Repository\nDesign rules here.\n"
	const body = "# Brainstorm\nAsk first.\n"
	s.HarnessContract = filepath.Join(t.TempDir(), "AGENTS.md")
	putSkillText(t, s.HarnessContract, repository)
	putSkillText(t, filepath.Join(s.Worktree, "AGENTS.md"), "Not designer instructions")
	putSkillText(t, filepath.Join(s.RoleContracts, "designer", "skills", "brainstorm.md"), skillFileText("Explore the request", body))
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "reply" || len(p.requests) != 2 {
		t.Fatal(r, err)
	}
	want := repositoryInstructions + "\n\n" + repository + "\n\n" + contract + "\n\n" + designerToolInstructions + "\n\n" + skillInstructions + "\n\n- brainstorm: Explore the request"
	for _, req := range p.requests {
		if req.Instructions != want {
			t.Fatalf("instructions=%q want=%q", req.Instructions, want)
		}
		var names []string
		for _, tool := range req.Tools {
			names = append(names, tool.Name)
		}
		if !reflect.DeepEqual(names, []string{"read_file", "list_dir", "search", "save_draft", "update_card", "reply", "skill"}) {
			t.Fatal(names)
		}
	}
	if got := skillOutput(t, p.requests[1].Items, "skill"); got != body {
		t.Fatalf("body=%q", got)
	}
}
