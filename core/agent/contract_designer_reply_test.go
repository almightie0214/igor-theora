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
)

func TestDesignerReply(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"DesignChoiceValidation", checkDesignChoiceValidation},
		{"DesignChoiceKinds", checkDesignChoiceKinds},
		{"DesignChoiceSchema", checkDesignChoiceSchema},
		{"TaskAnswersSchema", checkTaskAnswersSchema},
		{"DesignerDraftAction", checkDesignerDraftAction},
		{"DesignChoiceProducerDisabled", checkDesignChoiceProducerDisabled},
		{"ReplyAfterCalls", checkReplyAfterCalls},
		{"DraftSchema", checkDraftSchema},
		{"DraftArguments", checkDraftArguments},
		{"DraftArgumentErrors", checkDraftArgumentErrors},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkDesignChoiceValidation(t *testing.T) {
	valid := validChoice()
	if _, err := ParseDesignChoice(choiceJSON(t, valid)); err != nil {
		t.Fatal(err)
	}
	questions := func(c *DesignChoice) *DesignQuestion { return &c.Questions[0] }
	for _, mutate := range []func(*DesignChoice){
		func(c *DesignChoice) { c.Questions = c.Questions[:0] },
		func(c *DesignChoice) {
			c.Questions = []DesignQuestion{c.Questions[0], c.Questions[0], c.Questions[0], c.Questions[0], c.Questions[0]}
		},
		func(c *DesignChoice) { questions(c).Title = "" },
		func(c *DesignChoice) { questions(c).Title = strings.Repeat("한", 161) },
		func(c *DesignChoice) { questions(c).Title = " 첫째" },
		func(c *DesignChoice) { questions(c).Title = "첫째\n가짜" },
		func(c *DesignChoice) { questions(c).Description = strings.Repeat("한", 401) },
		func(c *DesignChoice) { questions(c).Options = questions(c).Options[:1] },
		func(c *DesignChoice) {
			options := questions(c).Options
			questions(c).Options = append(options, options...)
			questions(c).Options = append(questions(c).Options, questions(c).Options...)
		},
		func(c *DesignChoice) { questions(c).Options[1].ID = "a" },
		func(c *DesignChoice) { questions(c).Options[0].ID = "한" },
		func(c *DesignChoice) { questions(c).Options[0].ID = "a.b" },
		func(c *DesignChoice) { questions(c).Options[0].ID = strings.Repeat("a", 41) },
		func(c *DesignChoice) { questions(c).Options[0].Label = "" },
		func(c *DesignChoice) { questions(c).Options[0].Label = strings.Repeat("한", 121) },
		func(c *DesignChoice) { questions(c).Options[0].Label = "첫째\n" },
		func(c *DesignChoice) { questions(c).Options[0].Description = strings.Repeat("한", 401) },
		func(c *DesignChoice) { questions(c).Recommended = "missing" },
	} {
		c := validChoice()
		mutate(&c)
		if _, err := ParseDesignChoice(choiceJSON(t, c)); err == nil {
			t.Fatal("accepted invalid choice", c)
		}
	}
	for _, raw := range []string{"null", "{}", "[]", string(choiceJSON(t, valid)) + " {}", string(choiceJSON(t, valid)) + strings.Repeat(" ", 16384),
		`{"questions":[{"title":"x","options":[{"id":"a","label":"a","extra":1},{"id":"b","label":"b"}],"recommended":"a"}]}`,
		`{"title":"x","description":"","options":[{"id":"a","label":"a"},{"id":"b","label":"b"}],"recommended":"a"}`,
		`{"questions":[{"title":"x","options":[],"recommended":"a","extra":1}]}`} {
		if _, err := ParseDesignChoice(json.RawMessage(raw)); err == nil {
			t.Fatal("accepted", raw)
		}
	}
	c := validChoice()
	question := c.Questions[0]
	question.Title, question.Description = strings.Repeat("한", 160), strings.Repeat("한", 400)
	question.Options = []DesignChoiceOption{{ID: strings.Repeat("a", 40), Label: strings.Repeat("한", 120), Description: strings.Repeat("한", 400)}, {ID: "b", Label: "둘째"}}
	question.Recommended = question.Options[0].ID
	c.Questions = []DesignQuestion{question, question, question, question}
	if _, err := ParseDesignChoice(choiceJSON(t, c)); err != nil {
		t.Fatal("boundary", err)
	}
}

func checkDesignChoiceKinds(t *testing.T) {
	for _, kind := range []string{"draft", "revise", "register", "unknown"} {
		for _, tc := range []struct {
			name   string
			mutate func(*DesignChoice)
		}{
			{"valid", func(*DesignChoice) {}},
			{"reversed", func(c *DesignChoice) {
				options := c.Questions[0].Options
				options[0], options[1] = options[1], options[0]
			}},
			{"two questions", func(c *DesignChoice) { c.Questions = append(c.Questions, c.Questions[0]) }},
			{"three options", func(c *DesignChoice) {
				c.Questions[0].Options = append(c.Questions[0].Options, DesignChoiceOption{ID: "other", Label: "다른 것"})
			}},
			{"missing go", func(c *DesignChoice) {
				c.Questions[0].Options[0].ID, c.Questions[0].Recommended = "other", "other"
			}},
			{"missing later", func(c *DesignChoice) { c.Questions[0].Options[1].ID = "other" }},
			{"duplicate go", func(c *DesignChoice) { c.Questions[0].Options[1].ID = "go" }},
		} {
			valid := (tc.name == "valid" || tc.name == "reversed") && kind != "unknown"
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				choice := validChoice()
				choice.Kind = kind
				choice.Questions[0].Options[0].ID, choice.Questions[0].Options[1].ID = "go", "later"
				choice.Questions[0].Recommended = "go"
				tc.mutate(&choice)
				raw := choiceJSON(t, map[string]any{"kind": kind, "questions": choice.Questions})
				stored, err := ParseDesignChoice(raw)
				if (err == nil) != valid || (valid && !reflect.DeepEqual(stored, &choice)) {
					t.Fatalf("stored card = %+v, error = %v, valid = %v", stored, err, valid)
				}
				s, p := testSpec(t, response(call("reply", `{"text":"질문","decision":`+string(raw)+`}`)), response(call("reply", `{"text":"수정한 답"}`)))
				s.Role, s.AcceptsChoices = "designer", true
				r, err := Run(t.Context(), s)
				if err != nil || r.Reply == nil {
					t.Fatal(r, err)
				}
				if valid && kind != "register" {
					if !reflect.DeepEqual(r.Reply.Decision, &choice) || len(p.requests) != 1 {
						t.Fatal("card not retained", r, len(p.requests))
					}
				} else {
					if r.Reply.Text != "수정한 답" || r.Reply.Decision != nil || len(p.requests) != 2 {
						t.Fatal("invalid producer card accepted", r, len(p.requests))
					}
					if out := skillOutput(t, p.requests[1].Items, "reply"); !strings.HasPrefix(out, "tool_error:") {
						t.Fatal(out)
					}
				}
			})
		}
	}
}

func checkDesignChoiceSchema(t *testing.T) {
	s, p := testSpec(t, response(call("reply", `{"text":"답"}`)))
	s.Role, s.AcceptsChoices = "designer", true
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	for _, tool := range p.requests[0].Tools {
		if tool.Name != "reply" {
			continue
		}
		var schema draftToolSchema
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
			t.Fatal(err)
		}
		decision := schema.Properties["decision"]
		kind := decision.Properties["kind"]
		if kind.Type != "string" || !reflect.DeepEqual(kind.Enum, []string{"draft", "revise"}) {
			t.Fatalf("decision kind schema = %+v", kind)
		}
		if !reflect.DeepEqual(decision.Required, []string{"questions"}) {
			t.Fatal("kind must remain optional", decision.Required)
		}
		return
	}
	t.Fatal("reply not advertised")
}

func checkTaskAnswersSchema(t *testing.T) {
	s, p := testSpec(t, response(call("reply", `{"text":"답"}`)))
	s.Role = "designer"
	s.CheckTaskAnswers = func(context.Context, []TaskAnswer) error { return nil }
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	for _, tool := range p.requests[0].Tools {
		if tool.Name != "reply" {
			continue
		}
		var schema draftToolSchema
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
			t.Fatal(err)
		}
		answers := schema.Properties["task_answers"]
		if answers.Type != "array" || answers.Items == nil {
			t.Fatalf("task_answers schema = %+v", answers)
		}
		text := answers.Items.Properties["text"]
		if text.Type != "string" || strings.TrimSpace(text.Description) == "" {
			t.Fatalf("task_answers.text needs a string field and description: %+v", text)
		}
		return
	}
	t.Fatal("reply not advertised")
}

func TestDraftActionSchema(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t, response(call("reply", `{"text":"done"}`)))
	s.Role = "designer"
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range p.requests[0].Tools {
		if tool.Name != "reply" {
			continue
		}
		found = true
		var schema draftToolSchema
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
			t.Fatal(err)
		}
		checkDraftSchemaObject(t, schema.Properties["draft_action"], "action revision draft", map[string]string{
			"action": "string", "revision": "integer", "draft": "string",
		})
	}
	if !found {
		t.Fatal("reply tool not advertised")
	}
	for _, valid := range []string{"D-1", "D-42"} {
		t.Run("accept/"+valid, func(t *testing.T) {
			raw := `{"text":"답","draft_action":{"action":"review","revision":2,"draft":"` + valid + `"}}`
			s, p := testSpec(t, response(call("reply", raw)))
			s.Role = "designer"
			r, err := Run(t.Context(), s)
			want := &ReplyResult{Action: "reply", Text: "답", DraftAction: &DraftAction{Action: "review", Revision: 2, Draft: valid}}
			if err != nil || r.Kind != "reply" || !reflect.DeepEqual(r.Reply, want) || len(p.requests) != 1 {
				t.Fatalf("got (%+v, %v), want %+v", r, err, want)
			}
		})
	}
	for _, rejected := range []string{
		`{"action":"review","revision":1,"draft":"draft"}`,
		`{"action":"register","revision":1,"draft":"my-goal"}`,
		`{"action":"review","revision":1,"draft":"G-1"}`,
		`{"action":"review","revision":1,"draft":"D-0"}`,
		`{"action":"review","revision":1,"draft":"D-01"}`,
		`{"action":"review","revision":1,"draft":"d-1"}`,
		`{"action":"review","revision":1,"goal":"draft"}`,
		`{"action":"review","revision":1,"goal":"D-1"}`,
	} {
		t.Run("reject/"+rejected, func(t *testing.T) {
			s, p := testSpec(t, response(call("reply", `{"text":"bad","draft_action":`+rejected+`}`)), response(call("reply", `{"text":"valid"}`)))
			s.Role = "designer"
			r, err := Run(t.Context(), s)
			if err != nil || r.Reply == nil || r.Reply.Text != "valid" || r.Reply.DraftAction != nil || len(p.requests) != 2 {
				t.Fatalf("rejected proposal accepted: %+v %v", r, err)
			}
			if out := skillOutput(t, p.requests[1].Items, "reply"); !strings.HasPrefix(out, "tool_error:") {
				t.Fatal(out)
			}
		})
	}
}

func checkDesignerDraftAction(t *testing.T) {
	t.Parallel()
	choice := validChoice()
	for _, tc := range []struct {
		name, args string
		want       ReplyResult
	}{
		{"plain", `{"text":"답"}`, ReplyResult{Action: "reply", Text: "답"}},
		{"review", `{"text":"답","draft_action":{"action":"review","revision":3,"draft":"D-1"}}`, ReplyResult{Action: "reply", Text: "답", DraftAction: &DraftAction{Action: "review", Revision: 3, Draft: "D-1"}}},
		{"register", `{"text":"답","draft_action":{"action":"register","revision":3,"draft":"D-12"}}`, ReplyResult{Action: "reply", Text: "답", DraftAction: &DraftAction{Action: "register", Revision: 3, Draft: "D-12"}}},
		{"decision", `{"text":"답","decision":` + string(choiceJSON(t, choice)) + `}`, ReplyResult{Action: "reply", Text: "답", Decision: &choice}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t, response(call("reply", tc.args)))
			s.Role, s.AcceptsChoices = "designer", tc.want.Decision != nil
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "reply" || !reflect.DeepEqual(r.Reply, &tc.want) || len(p.requests) != 1 {
				t.Fatal(r, err)
			}
			for _, tool := range p.requests[0].Tools {
				if tool.Name == "reply" && strings.Contains(string(tool.Parameters), `"decision"`) != s.AcceptsChoices {
					t.Fatal("wrong decision capability", string(tool.Parameters))
				}
			}
		})
	}
	for _, proposal := range []string{
		`null`, `[]`, `"register"`, `true`, `1`, `{}`,
		`{"action":"other","revision":1,"draft":"D-1"}`,
		`{"action":"delete","revision":1,"draft":"D-1"}`,
		`{"action":1,"revision":1,"draft":"D-1"}`,
		`{"action":"register","revision":0,"draft":"D-1"}`,
		`{"action":"register","revision":-1,"draft":"D-1"}`,
		`{"action":"register","revision":1.5,"draft":"D-1"}`,
		`{"action":"register","revision":"1","draft":"D-1"}`,
		`{"action":"register","revision":null,"draft":"D-1"}`,
		`{"action":"register","revision":9223372036854775808,"draft":"D-1"}`,
		`{"action":"register","revision":1,"draft":" "}`,
		`{"action":"register","revision":1,"draft":"draft"}`,
		`{"action":"register","revision":1,"draft":"D-0"}`,
		`{"action":"register","revision":1,"draft":"D-01"}`,
		`{"action":"register","revision":1,"draft":"D-9223372036854775808"}`,
		`{"action":"register","revision":1,"draft":1}`,
		`{"action":"register","revision":1,"draft":null}`,
		`{"action":"register","revision":1,"goal":"D-1"}`,
		`{"action":"delete","revision":1}`,
		`{"action":"register","revision":1,"draft":"D-1","extra":true}`,
	} {
		t.Run(proposal, func(t *testing.T) {
			s, p := testSpec(t, response(call("reply", `{"text":"bad","draft_action":`+proposal+`}`)), response(call("reply", `{"text":"valid"}`)))
			s.Role = "designer"
			r, err := Run(context.Background(), s)
			if err != nil || r.Reply == nil || r.Reply.Text != "valid" || r.Reply.DraftAction != nil || len(p.requests) != 2 {
				t.Fatal(r, err)
			}
			if out := skillOutput(t, p.requests[1].Items, "reply"); !strings.HasPrefix(out, "tool_error:") {
				t.Fatal(out)
			}
		})
	}
}

func checkDesignChoiceProducerDisabled(t *testing.T) {
	for _, capable := range []bool{false, true} {
		raw := `{"text":"question","decision":` + string(choiceJSON(t, validChoice()))
		if capable {
			raw += `,"draft_action":{"action":"register","revision":1,"draft":"D-1"}`
		}
		raw += `}`
		s, p := testSpec(t, response(call("reply", raw)), response(call("reply", `{"text":"valid"}`)))
		s.Role, s.AcceptsChoices = "designer", capable
		r, err := Run(t.Context(), s)
		if err != nil || r.Reply == nil || !reflect.DeepEqual(r.Reply, &ReplyResult{Action: "reply", Text: "valid"}) || len(p.requests) != 2 {
			t.Fatal(r, err)
		}
		if out := skillOutput(t, p.requests[1].Items, "reply"); !strings.HasPrefix(out, "tool_error:") {
			t.Fatal("accepted unsupported or mixed decision", out)
		}
		for _, tool := range p.requests[0].Tools {
			if tool.Name == "reply" && strings.Contains(string(tool.Parameters), `"decision"`) != capable {
				t.Fatal("wrong decision capability", string(tool.Parameters))
			}
		}
	}
}

func checkReplyAfterCalls(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"allow", "deny", "error", "reply first"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			folder := t.TempDir()
			path := filepath.Join(folder, "note")
			write := call("write_file", string(choiceJSON(t, map[string]string{"path": path, "content": "saved"})))
			write.CallID = "write"
			if mode == "error" {
				write.Arguments = `{}`
			}
			early := call("reply", `{"text":"premature"}`)
			early.CallID = "early"
			first := response(write, early)
			if mode == "reply first" {
				first = response(early, write)
			}
			s, p := testSpec(t, first, response(call("reply", `{"text":"after results"}`)))
			s.Role = "designer"
			s.Assistant = newAssistantLoop(t, folder).spec.Assistant
			s.Assistant.Tainted, s.Assistant.MemoryDir = true, folder
			s.Assistant.Review = func(context.Context, AssistantAsk) (map[string]float64, error) {
				return map[string]float64{"destructive": 1}, nil
			}
			asked := 0
			s.Assistant.Ask = func(context.Context, AssistantAsk) string {
				asked++
				return mode
			}
			r, err := Run(t.Context(), s)
			want, requests := "after results", 2
			if mode == "reply first" {
				want, requests = "premature", 1
			}
			if err != nil || r.Reply == nil || r.Reply.Text != want || len(p.requests) != requests {
				t.Fatal(r, err, len(p.requests))
			}
			assertAnsweredCalls(t, r.Conversation.Items)
			if requests == 2 {
				out := skillOutput(t, p.requests[1].Items, "early")
				loopEqual(t, out, "tool_error: reply는 다른 호출과 한 응답에 보낼 수 없다. 호출 결과를 읽고 reply만 보낸다")
				prefix := map[string]string{"allow": "ok", "deny": "tool_denied:", "error": "tool_error:"}[mode]
				if out := skillOutput(t, p.requests[1].Items, "write"); !strings.HasPrefix(out, prefix) {
					t.Fatal("missing preceding call result", out)
				}
			}
			loopEqual(t, asked, map[string]int{"allow": 1, "deny": 1}[mode])
			if mode == "allow" {
				assistantContents(t, path, "saved")
			} else if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("write executed", err)
			}
		})
	}
}

func checkDraftArguments(t *testing.T) {
	design, empty := "draft", ""
	goal := json.RawMessage(`{"id":"draft"}`)
	edits := []DraftEdit{{Old: "before", New: "after"}, {Old: "after", New: ""}}
	for _, tc := range []struct {
		name, raw string
		want      DraftArguments
		failure   error
	}{
		{"complete", `{"design":"draft","goal":{"id":"draft"}}`, DraftArguments{Design: &design, Goal: goal}, nil},
		{"complete-id", `{"id":"D-1","design":"draft","goal":{"id":"draft"}}`, DraftArguments{ID: "D-1", Design: &design, Goal: goal}, nil},
		{"empty-design", `{"id":"D-1","design":""}`, DraftArguments{ID: "D-1", Design: &empty}, nil},
		{"edits", `{"id":"D-1","edits":[{"old":"before","new":"after"},{"old":"after","new":""}]}`, DraftArguments{ID: "D-1", Edits: edits}, nil},
		{"goal-only", `{"id":"D-1","goal":{"id":"draft"}}`, DraftArguments{ID: "D-1", Goal: goal}, nil},
		{"both", `{"id":"D-1","edits":[{"old":"before","new":"after"},{"old":"after","new":""}],"goal":{"id":"draft"}}`, DraftArguments{ID: "D-1", Edits: edits, Goal: goal}, nil},
		{"id-only", `{"id":"D-1"}`, DraftArguments{ID: "D-1"}, nil},
		{"save-error", `{"id":"D-1"}`, DraftArguments{ID: "D-1"}, errors.New("saved draft not found")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t, response(call("save_draft", tc.raw)), response(call("reply", `{"text":"continued"}`)))
			recorder := &draftRecorder{out: "saved D-1 revision 2", err: tc.failure}
			s.Role, s.Design = "designer", recorder
			r, err := Run(t.Context(), s)
			if err != nil || r.Reply == nil || r.Reply.Text != "continued" || len(p.requests) != 2 {
				t.Fatal(r, err)
			}
			if !reflect.DeepEqual(recorder.arguments, []DraftArguments{tc.want}) {
				t.Fatalf("arguments = %#v, want %#v", recorder.arguments, tc.want)
			}
			want := recorder.out
			if tc.failure != nil {
				want = "tool_error: " + tc.failure.Error()
			}
			if out := skillOutput(t, p.requests[1].Items, "save_draft"); out != want {
				t.Fatal(out)
			}
		})
	}
}

type draftToolSchema struct {
	Enum        []string
	Type        string
	Description string
	Properties  map[string]draftToolSchema
	Required    []string
	Items       *draftToolSchema
}

func checkDraftSchema(t *testing.T) {
	s, p := testSpec(t, response(call("reply", `{"text":"done"}`)))
	s.Role = "designer"
	if _, err := Run(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	for _, tool := range p.requests[0].Tools {
		if tool.Name != "save_draft" {
			continue
		}
		var schema draftToolSchema
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
			t.Fatal(err)
		}
		checkDraftSchemaObject(t, schema, "", map[string]string{"id": "string", "design": "string", "edits": "array", "goal": "object"})
		goal := schema.Properties["goal"]
		checkDraftSchemaObject(t, goal, "id title spec", map[string]string{
			"id": "string", "title": "string", "summary": "string", "defect_of": "string", "related_goals": "array", "spec": "string", "tasks": "array",
		})
		if items := goal.Properties["related_goals"].Items; items == nil || items.Type != "string" {
			t.Fatalf("related_goals items: %+v", items)
		}
		task := goal.Properties["tasks"].Items
		if task == nil {
			t.Fatal("tasks items missing")
		}
		checkDraftSchemaObject(t, *task, "id title spec touches", map[string]string{
			"id": "string", "title": "string", "spec": "string", "deps": "array", "touches": "array", "allowed": "array", "checks": "array", "brief": "object",
		})
		for _, name := range []string{"deps", "touches", "allowed"} {
			if items := task.Properties[name].Items; items == nil || items.Type != "string" {
				t.Fatalf("%s items: %+v", name, items)
			}
		}
		checks := task.Properties["checks"].Items
		if checks == nil || checks.Type != "array" || checks.Items == nil || checks.Items.Type != "string" {
			t.Fatalf("checks items: %+v", checks)
		}
		checkDraftSchemaObject(t, task.Properties["brief"], "why what how", map[string]string{"why": "string", "what": "string", "how": "string"})
		return
	}
	t.Fatal("save_draft not advertised")
}

func checkDraftSchemaObject(t *testing.T, schema draftToolSchema, required string, properties map[string]string) {
	t.Helper()
	if schema.Type != "object" || !reflect.DeepEqual(schema.Required, strings.Fields(required)) || len(schema.Properties) != len(properties) {
		t.Fatalf("object schema: %+v", schema)
	}
	for name, kind := range properties {
		if schema.Properties[name].Type != kind {
			t.Errorf("%s type = %q, want %q", name, schema.Properties[name].Type, kind)
		}
	}
}

func checkDraftArgumentErrors(t *testing.T) {
	for _, raw := range []string{
		`null`, `[]`, `{}`, `{} {}`, `{"id":"D-1","extra":true}`,
		`{"id":null}`, `{"id":"D-1","design":null}`, `{"id":"D-1","edits":null}`, `{"id":"D-1","goal":null}`,
		`{"id":""}`, `{"id":"draft"}`, `{"id":"D-0"}`, `{"id":"D-01"}`, `{"id":"G-1"}`, `{"id":2}`, `{"id":"D-1","design":2}`,
		`{"id":"D-1","goal":[]}`, `{"id":"D-1","goal":"bad"}`, `{"goal":{}}`, `{"goal":{"id":"draft"}}`,
		`{"edits":[{"old":"old","new":"new"}],"goal":{"id":"draft"}}`,
		`{"design":"draft"}`, `{"edits":[{"old":"old","new":"new"}]}`,
		`{"id":"D-1","design":"draft","edits":[{"old":"old","new":"new"}]}`,
		`{"id":"D-1","edits":[]}`, `{"id":"D-1","edits":{}}`, `{"id":"D-1","edits":[null]}`,
		`{"id":"D-1","edits":[{}]}`, `{"id":"D-1","edits":[{"old":"old"}]}`,
		`{"id":"D-1","edits":[{"new":"new"}]}`, `{"id":"D-1","edits":[{"old":"","new":"new"}]}`,
		`{"id":"D-1","edits":[{"old":null,"new":"new"}]}`, `{"id":"D-1","edits":[{"old":"old","new":null}]}`,
		`{"id":"D-1","edits":[{"old":1,"new":"new"}]}`, `{"id":"D-1","edits":[{"old":"old","new":false}]}`,
		`{"id":"D-1","edits":[{"old":"old","new":"new","extra":true}]}`,
	} {
		t.Run(raw, func(t *testing.T) {
			s, p := testSpec(t, response(call("save_draft", raw)), response(call("reply", `{"text":"corrected"}`)))
			recorder := &draftRecorder{}
			s.Role, s.Design = "designer", recorder
			r, err := Run(t.Context(), s)
			if err != nil || r.Reply == nil || r.Reply.Text != "corrected" || len(p.requests) != 2 || len(recorder.arguments) != 0 {
				t.Fatal(r, err, recorder.arguments)
			}
			if out := skillOutput(t, p.requests[1].Items, "save_draft"); !strings.HasPrefix(out, "tool_error:") {
				t.Fatal("invalid arguments reached save", out)
			}
		})
	}
}

func choiceJSON(t *testing.T, choice any) json.RawMessage {
	data, err := json.Marshal(choice)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func validChoice() DesignChoice {
	return DesignChoice{Questions: []DesignQuestion{
		{Title: "방식을 선택하세요", Description: "직접 입력도 가능", Options: []DesignChoiceOption{{ID: "a", Label: "첫째"}, {ID: "b", Label: "둘째"}}, Recommended: "a"},
	}}
}
