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
	for _, action := range []string{"review", "register", ""} {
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
			if err != nil || r.Maestro.Text != "valid" || r.Maestro.DraftAction != nil || len(p.requests) != 2 {
				t.Fatal(r, err)
			}
			if out := skillOutput(t, p.requests[1].Items, "reply"); !strings.HasPrefix(out, "tool_error:") {
				t.Fatal(out)
			}
		})
	}
}

func checkDesignChoiceProducerDisabled(t *testing.T) {
	raw := `{"text":"question","decision":` + string(choiceJSON(t, validChoice())) + `}`
	if _, err := parseDesignReply(raw); err == nil {
		t.Fatal("external decision producer was enabled")
	}
	for _, schema := range designerSchemas() {
		data := choiceJSON(t, schema)
		if strings.Contains(string(data), `"decision"`) {
			t.Fatal("advertised decision", string(data))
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
