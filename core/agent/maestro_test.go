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
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

type recordedActions struct {
	calls  []string
	values []string
	err    error
}

func (a *recordedActions) record(name, value string) error {
	a.calls = append(a.calls, name)
	a.values = append(a.values, value)
	return a.err
}
func (a *recordedActions) Answer(text string) error        { return a.record("answer", text) }
func (a *recordedActions) Retry(reason string) error       { return a.record("retry", reason) }
func (a *recordedActions) GrantBudget(reason string) error { return a.record("grant_budget", reason) }
func (a *recordedActions) CloseGoal(reason string) error   { return a.record("close_goal", reason) }
func (a *recordedActions) AddGoal(data []byte) error       { return a.record("add_goal", string(data)) }
func (a *recordedActions) UpdateGoal(data []byte) error    { return a.record("update_goal", string(data)) }

func TestMaestroToolsCallActions(t *testing.T) {
	t.Parallel()
	t.Run("ordered add and answer", func(t *testing.T) {
		goal := `{"id":"next","title":"Next","spec":"Work","tasks":[]}`
		s, p := testSpec(t, response(call("add_goal", `{"goal":`+goal+`}`), call("answer", `{"text":"Use the specified path"}`), call("retry", `{}`)))
		a := &recordedActions{}
		s.Role, s.Actions = "maestro", a
		r, err := Run(context.Background(), s)
		if err != nil || r.Kind != "answer" || r.Maestro == nil {
			t.Fatalf("result=%+v err=%v", r, err)
		}
		if !reflect.DeepEqual(a.calls, []string{"add_goal", "answer"}) || !reflect.DeepEqual(a.values, []string{goal, "Use the specified path"}) {
			t.Fatalf("actions=%+v", a)
		}
		data, err := json.Marshal(r.Maestro)
		if err != nil || string(data) != `{"action":"answer","text":"Use the specified path"}` {
			t.Fatalf("result JSON=%s err=%v", data, err)
		}
		for _, item := range r.Conversation.Items {
			if item.Name == "retry" {
				t.Fatal("ignored call retained")
			}
		}
		if len(p.requests) != 1 {
			t.Fatalf("requests=%d", len(p.requests))
		}
	})
	for _, tc := range []struct{ name, args string }{
		{"answer", `{"text":"answer"}`}, {"retry", `{}`}, {"close_goal", `{"reason":"replaced"}`},
		{"add_goal", `{"goal":{"id":"new"}}`}, {"update_goal", `{"goal":{"id":"old"}}`},
	} {
		t.Run(tc.name+" rejected", func(t *testing.T) {
			s, p := testSpec(t, response(call(tc.name, tc.args)), response(call("reply", `{"text":"Human action required"}`)))
			a := &recordedActions{err: errors.New("store refused")}
			s.Role, s.Actions = "maestro", a
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "reply" || len(p.requests) != 2 || !reflect.DeepEqual(a.calls, []string{tc.name}) {
				t.Fatalf("result=%+v actions=%+v err=%v", r, a, err)
			}
			last := p.requests[1].Items[len(p.requests[1].Items)-1]
			if last.Output != "tool_error: store refused" {
				t.Fatalf("output=%+v", last)
			}
		})
	}
	for _, tc := range []struct {
		name, args string
		want       MaestroResult
	}{
		{"reply", `{"text":"Proceed as instructed"}`, MaestroResult{Action: "reply", Text: "Proceed as instructed"}},
		{"escalate", `{"reason":"Log in to the provider"}`, MaestroResult{Action: "escalate", Reason: "Log in to the provider", To: "human"}},
		{"retry", `{}`, MaestroResult{Action: "retry"}},
		{"close_goal", `{"reason":"Replaced by smaller Goals"}`, MaestroResult{Action: "close_goal", Reason: "Replaced by smaller Goals"}},
	} {
		t.Run(tc.name+" success", func(t *testing.T) {
			s, _ := testSpec(t, response(call(tc.name, tc.args), call("add_goal", `{"goal":{}}`)))
			a := &recordedActions{}
			s.Role, s.Actions = "maestro", a
			r, err := Run(context.Background(), s)
			if err != nil || r.Maestro == nil || *r.Maestro != tc.want {
				t.Fatalf("result=%+v err=%v", r, err)
			}
			want := []string{tc.name}
			if tc.name == "reply" || tc.name == "escalate" {
				want = nil
			}
			if !reflect.DeepEqual(a.calls, want) {
				t.Fatalf("actions=%+v", a)
			}
		})
	}
	t.Run("update then answer", func(t *testing.T) {
		s, _ := testSpec(t, response(call("update_goal", `{"goal":{"id":"old"}}`), call("answer", `{"text":"Updated"}`)))
		a := &recordedActions{}
		s.Role, s.Actions = "maestro", a
		r, err := Run(context.Background(), s)
		if err != nil || r.Kind != "answer" || !reflect.DeepEqual(a.calls, []string{"update_goal", "answer"}) {
			t.Fatalf("result=%+v actions=%+v err=%v", r, a, err)
		}
	})
	t.Run("restart mode", testMaestroRestartMode)
}

func testMaestroRestartMode(t *testing.T) {
	for _, once := range []bool{false, true} {
		s, p := testSpec(t, response(call("restart", `{}`)), response(call("reply", `{"text":"No restart"}`)))
		a := &recordedActions{}
		s.Role, s.Actions, s.MaestroOnce = "maestro", a, once
		r, err := Run(context.Background(), s)
		wantKind := "reply"
		if once {
			wantKind = "restart"
		}
		if err != nil || r.Kind != wantKind || len(a.calls) != 0 {
			t.Fatalf("once=%v result=%+v err=%v", once, r, err)
		}
		names := []string{}
		for _, tool := range p.requests[0].Tools {
			names = append(names, tool.Name)
		}
		want := []string{"read_file", "list_dir", "search", "answer", "retry", "grant_budget", "close_goal", "reply", "escalate", "add_goal", "update_goal"}
		if once {
			want = append(want, "restart")
		}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("tools=%v want=%v", names, want)
		}
		if !once && p.requests[1].Items[len(p.requests[1].Items)-1].Output != "unknown tool: restart" {
			t.Fatal("ordinary run accepted restart")
		}
	}
}

func TestMaestroInvalidArgumentsAndToolBoundary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, args string }{
		{"answer", `{}`}, {"answer", `{"text":null}`}, {"answer", `{"text":42}`}, {"reply", `{"text":" "}`},
		{"escalate", `{"reason":"ok","extra":true}`}, {"retry", `{"text":"bad"}`},
		{"add_goal", `{"goal":[]}`}, {"add_goal", `{"goal":null}`}, {"update_goal", `{"goal":"bad"}`},
		{"retry", `null`}, {"retry", `[]`}, {"retry", `{} {}`},
		{"run", `{"argv":["go","version"]}`}, {"write_file", `{"path":"bad","content":"bad"}`},
		{"edit_file", `{}`}, {"delete_file", `{}`}, {"read_output", `{"call_id":"old"}`}, {"diff", `{}`},
		{"submit", `{"summary":"bad","tests_run":[]}`}, {"ask_user", `{"question":"bad"}`},
	} {
		t.Run(tc.name+tc.args, func(t *testing.T) {
			s, p := testSpec(t, response(call(tc.name, tc.args)), response(call("reply", `{"text":"done"}`)))
			a := &recordedActions{}
			s.Role, s.Actions = "maestro", a
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "reply" || len(a.calls) != 0 {
				t.Fatalf("result=%+v actions=%+v err=%v", r, a, err)
			}
			out := p.requests[1].Items[len(p.requests[1].Items)-1].Output
			if !strings.HasPrefix(out, "tool_error:") && !strings.HasPrefix(out, "unknown tool:") {
				t.Fatalf("not rejected: %s", out)
			}
		})
	}
}

func TestEscalateToStored(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		enabled, consult bool
		arg, want        string
	}{
		{"off_default", false, false, ``, "human"},
		{"off_human", false, false, `,"to":"human"`, "human"},
		{"off_designer", false, false, `,"to":"designer"`, ""},
		{"on_default", true, false, ``, "designer"},
		{"on_human", true, false, `,"to":"human"`, "human"},
		{"on_designer", true, false, `,"to":"designer"`, "designer"},
		{"on_invalid", true, false, `,"to":"other"`, ""},
		{"on_empty", true, false, `,"to":""`, ""},
		{"on_number", true, false, `,"to":7`, ""},
		{"on_null", true, false, `,"to":null`, ""},
		{"consult_default", true, true, ``, "human"},
		{"consult_human", true, true, `,"to":"human"`, "human"},
		{"consult_designer", true, true, `,"to":"designer"`, ""},
		{"consult_off_default", false, true, ``, "human"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t, response(call("escalate", `{"reason":"Decide"`+tc.arg+`}`)), response(call("reply", `{"text":"continued"}`)))
			s.Role, s.ConsultEnabled, s.Consult = "maestro", tc.enabled, tc.consult
			if tc.consult {
				s.Role = "designer"
			}
			r, err := Run(context.Background(), s)
			if err != nil || r.Maestro == nil {
				t.Fatalf("result=%+v err=%v", r, err)
			}
			if tc.want == "" {
				if r.Kind != "reply" || len(p.requests) != 2 || !strings.HasPrefix(p.requests[1].Items[len(p.requests[1].Items)-1].Output, "tool_error:") {
					t.Fatalf("invalid destination did not continue: %+v requests=%+v", r, p.requests)
				}
			} else {
				data, err := json.Marshal(r.Maestro)
				if err != nil || string(data) != `{"action":"escalate","reason":"Decide","to":"`+tc.want+`"}` || len(p.requests) != 1 {
					t.Fatalf("stored=%s err=%v calls=%d", data, err, len(p.requests))
				}
			}
			checkEscalateSchema(t, p.requests[0].Tools, tc.enabled && !tc.consult)
		})
	}
}

func checkEscalateSchema(t *testing.T, tools []codex.ToolSpec, enabled bool) {
	for _, tool := range tools {
		if tool.Name != "escalate" {
			continue
		}
		var schema struct {
			Properties map[string]struct{ Enum []string }
			Required   []string
		}
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
			t.Fatal(err)
		}
		want := []string{"human"}
		if enabled {
			want = append(want, "designer")
		}
		if !reflect.DeepEqual(schema.Properties["to"].Enum, want) || !reflect.DeepEqual(schema.Required, []string{"reason"}) {
			t.Fatalf("schema=%s", tool.Parameters)
		}
		return
	}
	t.Fatal("escalate schema missing")
}

func TestConsultToolSet(t *testing.T) {
	t.Parallel()
	denied := []string{"answer", "retry", "grant_budget", "close_goal", "add_goal", "restart", "skill", "save_draft", "update_card", "read_output", "run", "write_file"}
	var replies []codex.Response
	for _, name := range denied {
		replies = append(replies, response(call(name, `{}`)))
	}
	replies = append(replies, response(call("update_goal", `{"goal":{"id":"old"}}`)), response(call("reply", `{"text":"Use section 2"}`), call("add_goal", `{}`)))
	s, p := testSpec(t, replies...)
	a := &recordedActions{}
	s.Role, s.RoleContracts = "designer", filepath.Join("..", "..", "roles")
	s.Consult, s.MaestroOnce, s.ConsultEnabled, s.Actions = true, true, true, a
	r, err := Run(context.Background(), s)
	if err != nil || r.Kind != "reply" || r.Maestro.Text != "Use section 2" || len(p.requests) != len(denied)+2 || !reflect.DeepEqual(a.calls, []string{"update_goal"}) {
		t.Fatalf("result=%+v actions=%+v requests=%d err=%v", r, a, len(p.requests), err)
	}
	for i, name := range denied {
		items := p.requests[i+1].Items
		if out := items[len(items)-1].Output; out != "tool_error: not available in consult" {
			t.Fatalf("%s output=%q", name, out)
		}
	}
	var names []string
	for _, tool := range p.requests[0].Tools {
		names = append(names, tool.Name)
	}
	if !reflect.DeepEqual(names, []string{"read_file", "list_dir", "search", "reply", "escalate", "update_goal"}) {
		t.Fatalf("tools=%v", names)
	}
	checkConsultGuidance(t, p.requests[0].Instructions, s.RoleContracts)
}

func checkConsultGuidance(t *testing.T, guidance, contracts string) {
	if !strings.Contains(guidance, consultToolInstructions) || strings.Contains(guidance, designerToolInstructions) || strings.Contains(guidance, skillInstructions) {
		t.Fatalf("wrong consult guidance: %s", guidance)
	}
	contract, err := os.ReadFile(filepath.Join(contracts, "designer", "agent.md"))
	if err != nil || !strings.Contains(guidance, string(contract)) {
		t.Fatalf("designer contract absent: %v", err)
	}
}

func TestMaestroRoleContract(t *testing.T) {
	t.Parallel()
	contracts := filepath.Join("..", "..", "roles")
	data, err := os.ReadFile(filepath.Join(contracts, "maestro", "agent.md"))
	if err != nil {
		t.Fatal(err)
	}
	count := utf8.RuneCount(data)
	if count < 4000 || count > 16000 {
		t.Fatalf("contract characters=%d", count)
	}
	s, p := testSpec(t, response(call("reply", `{"text":"done"}`)))
	s.Role, s.RoleContracts = "maestro", contracts
	_, err = Run(context.Background(), s)
	if err != nil || p.requests[0].Instructions != string(data)+"\n\n"+maestroToolInstructions {
		t.Fatalf("role contract not loaded: %v", err)
	}
}
