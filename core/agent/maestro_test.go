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
		{"escalate", `{"reason":"Log in to the provider"}`, MaestroResult{Action: "escalate", Reason: "Log in to the provider"}},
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
