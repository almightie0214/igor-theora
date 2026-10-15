package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func choiceJSON(t *testing.T, choice any) json.RawMessage {
	data, err := json.Marshal(choice)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func validChoice() DesignChoice {
	return DesignChoice{Title: "방식을 선택하세요", Description: "직접 입력도 가능", Options: []DesignChoiceOption{{ID: "a", Label: "첫째"}, {ID: "b", Label: "둘째"}}, Recommended: "a"}
}

func TestDesignChoiceValidation(t *testing.T) {
	valid := validChoice()
	if _, err := ParseDesignChoice(choiceJSON(t, valid)); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*DesignChoice){
		func(c *DesignChoice) { c.Title = "" },
		func(c *DesignChoice) { c.Title = strings.Repeat("한", 161) },
		func(c *DesignChoice) { c.Description = strings.Repeat("한", 401) },
		func(c *DesignChoice) { c.Options = c.Options[:1] },
		func(c *DesignChoice) {
			c.Options = append(c.Options, c.Options...)
			c.Options = append(c.Options, c.Options...)
		},
		func(c *DesignChoice) { c.Options[1].ID = "a" },
		func(c *DesignChoice) { c.Options[0].ID = "한" },
		func(c *DesignChoice) { c.Options[0].ID = "a.b" },
		func(c *DesignChoice) { c.Options[0].ID = strings.Repeat("a", 41) },
		func(c *DesignChoice) { c.Options[0].Label = "" },
		func(c *DesignChoice) { c.Options[0].Label = strings.Repeat("한", 121) },
		func(c *DesignChoice) { c.Options[0].Description = strings.Repeat("한", 401) },
		func(c *DesignChoice) { c.Recommended = "missing" },
	} {
		c := validChoice()
		mutate(&c)
		if _, err := ParseDesignChoice(choiceJSON(t, c)); err == nil {
			t.Fatal("accepted invalid choice", c)
		}
	}
	for _, raw := range []string{"null", "{}", "[]", string(choiceJSON(t, valid)) + " {}", string(choiceJSON(t, valid)) + strings.Repeat(" ", 16384),
		`{"title":"x","options":[{"id":"a","label":"a","extra":1},{"id":"b","label":"b"}],"recommended":"a"}`,
		`{"title":"x","options":[],"recommended":"a","extra":1}`} {
		if _, err := ParseDesignChoice(json.RawMessage(raw)); err == nil {
			t.Fatal("accepted", raw)
		}
	}
	c := validChoice()
	c.Title, c.Description = strings.Repeat("한", 160), strings.Repeat("한", 400)
	c.Options[0] = DesignChoiceOption{ID: strings.Repeat("a", 40), Label: strings.Repeat("한", 120), Description: strings.Repeat("한", 400)}
	c.Recommended = c.Options[0].ID
	if _, err := ParseDesignChoice(choiceJSON(t, c)); err != nil {
		t.Fatal("boundary", err)
	}
}

func TestDesignChoiceProducerDisabled(t *testing.T) {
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
