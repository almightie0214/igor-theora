package agent

import (
	"context"
	"encoding/json"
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
		{"DesignerDraftAction", checkDesignerDraftAction},
		{"DesignChoiceProducerDisabled", checkDesignChoiceProducerDisabled},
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

func checkDesignerDraftAction(t *testing.T) {
	t.Parallel()
	choice := validChoice()
	for _, tc := range []struct {
		name, args string
		want       ReplyResult
	}{
		{"plain", `{"text":"답"}`, ReplyResult{Action: "reply", Text: "답"}},
		{"review", `{"text":"답","draft_action":{"action":"review","revision":3,"goal":"draft"}}`, ReplyResult{Action: "reply", Text: "답", DraftAction: &DraftAction{Action: "review", Revision: 3, Goal: "draft"}}},
		{"register", `{"text":"답","draft_action":{"action":"register","revision":3,"goal":"draft"}}`, ReplyResult{Action: "reply", Text: "답", DraftAction: &DraftAction{Action: "register", Revision: 3, Goal: "draft"}}},
		{"decision", `{"text":"답","decision":` + string(choiceJSON(t, choice)) + `}`, ReplyResult{Action: "reply", Text: "답", Decision: &choice}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t, response(call("reply", tc.args)))
			s.Role, s.AcceptsChoices = "designer", tc.want.Decision != nil
			r, err := Run(context.Background(), s)
			if err != nil || r.Kind != "reply" || r.Maestro != nil || !reflect.DeepEqual(r.Reply, &tc.want) || len(p.requests) != 1 {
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
		`{"action":"other","revision":1,"goal":"draft"}`,
		`{"action":"delete","revision":1,"goal":"draft"}`,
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
			if err != nil || r.Reply == nil || r.Reply.Text != "valid" || r.Reply.DraftAction != nil || r.Maestro != nil || len(p.requests) != 2 {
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
			raw += `,"draft_action":{"action":"register","revision":1,"goal":"draft"}`
		}
		raw += `}`
		s, p := testSpec(t, response(call("reply", raw)), response(call("reply", `{"text":"valid"}`)))
		s.Role, s.AcceptsChoices = "designer", capable
		r, err := Run(t.Context(), s)
		if err != nil || r.Reply == nil || *r.Reply != (ReplyResult{Action: "reply", Text: "valid"}) || r.Maestro != nil || len(p.requests) != 2 {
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
