package agent

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestDesignerChoicePayload(t *testing.T) {
	t.Parallel()
	valid := string(choiceJSON(t, validChoice()))
	raw := `{"text":"질문 원문","decision":` + valid + `}`
	r, err := parseDesignReply(raw, true)
	if err != nil || r.Text != "질문 원문" || !reflect.DeepEqual(r.Decision, ptrChoice()) {
		t.Fatal(r, err)
	}
	for _, bad := range []string{
		strings.Replace(raw, `"recommended":"a"`, `"recommended":"missing"`, 1),
		strings.Replace(raw, `"id":"b"`, `"id":"a"`, 1),
		strings.Replace(raw, `"title":`, `"extra":1,"title":`, 1),
		strings.Replace(raw, `"label":"첫째"`, `"label":""`, 1),
		`{"text":"x","decision":null}`, `{"text":"x","decision":[]}`,
		`{"text":"x","decision":{` + strings.Repeat(" ", 16384) + valid[1:] + `}`,
		`{"text":"x","decision":` + valid + `,"draft_action":{"action":"delete","revision":1,"goal":"draft"}}`,
		`{"text":"x","decision":` + valid + `,"draft_action":null}`,
	} {
		s, p := testSpec(t, response(call("reply", bad)), response(call("reply", `{"text":"corrected"}`)))
		s.Role, s.AcceptsChoices = "designer", true
		got, err := Run(context.Background(), s)
		if err != nil || got.Maestro.Text != "corrected" || got.Maestro.Decision != nil || len(p.requests) != 2 {
			t.Fatal(bad, got, err)
		}
		if out := skillOutput(t, p.requests[1].Items, "reply"); !strings.HasPrefix(out, "tool_error:") {
			t.Fatal(bad, out)
		}
	}
	s, p := testSpec(t, response(call("reply", raw)), response(call("reply", `{"text":"not reached"}`)))
	s.Role, s.AcceptsChoices = "designer", true
	got, err := Run(context.Background(), s)
	if err != nil || len(p.requests) != 1 || !reflect.DeepEqual(got.Maestro.Decision, ptrChoice()) {
		t.Fatal(got, err)
	}
	checkChoiceSchemas(t)
}

func ptrChoice() *DesignChoice { c := validChoice(); return &c }

func checkChoiceSchemas(t *testing.T) {
	for _, role := range []string{"designer", "reviewer", "maestro", "implementer"} {
		for _, flag := range []bool{false, true} {
			tools := specTools(Spec{Role: role, AcceptsChoices: flag})
			has := false
			for _, tool := range tools {
				var schema struct {
					Properties           map[string]json.RawMessage
					Required             []string
					AdditionalProperties bool
				}
				if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
					t.Fatal(err)
				}
				if raw, ok := schema.Properties["decision"]; ok {
					has = true
					checkChoiceSchema(t, raw)
				}
			}
			if has != (flag && role == "designer") {
				t.Fatal(role, flag, has)
			}
			if role != "designer" && !reflect.DeepEqual(tools, specTools(Spec{Role: role})) {
				t.Fatal("capability changed another role", role)
			}
		}
	}
}

func checkChoiceSchema(t *testing.T, raw json.RawMessage) {
	var d struct {
		Required             []string
		AdditionalProperties bool
		Properties           map[string]map[string]any
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if d.AdditionalProperties || !reflect.DeepEqual(d.Required, []string{"title", "options", "recommended"}) || d.Properties["title"]["maxLength"] != float64(160) || d.Properties["options"]["minItems"] != float64(2) || d.Properties["options"]["maxItems"] != float64(5) {
		t.Fatal(string(raw))
	}
}

func TestDesignerChoiceAnswerContext(t *testing.T) {
	t.Parallel()
	s, p := compactionSpec(t, 20000, 30000, deltaResponse(`{"notes":["older investigation"]}`), response(call("reply", `{"text":"answer applied"}`)))
	s.Role, s.AcceptsChoices = "designer", true
	answer := "# Turn\n# Choice answer · source 41\noption: b\n\n# Question\n" + string(choiceJSON(t, validChoice()))
	s.RoundMessage = answer
	r, err := Run(context.Background(), s)
	if err != nil || r.Maestro.Text != "answer applied" || len(p.requests) != 2 {
		t.Fatal(r, err)
	}
	if p.requests[0].Instructions != CheckpointInstructions || len(p.requests[0].Tools) != 0 {
		t.Fatal("no actual compaction", p.requests)
	}
	req := p.requests[1]
	if req.Items[len(req.Items)-1].Text != answer || !strings.Contains(req.Items[1].Text, "# Checkpoint") {
		t.Fatal(req.Items)
	}
	if !strings.Contains(string(choiceJSON(t, req.Tools)), `"decision"`) {
		t.Fatal("lost capability after compaction", req.Tools)
	}
}

func TestDesignerChoiceFalseResult(t *testing.T) {
	t.Parallel()
	raw := `{"text":"question","decision":` + string(choiceJSON(t, validChoice())) + `}`
	s, p := testSpec(t, response(call("reply", raw)), response(call("reply", `{"text":"old contract"}`)))
	s.Role = "designer"
	got, err := Run(context.Background(), s)
	if err != nil || got.Maestro.Text != "old contract" || got.Maestro.Decision != nil || len(p.requests) != 2 {
		t.Fatal(got, err)
	}
	if out := skillOutput(t, p.requests[1].Items, "reply"); !strings.HasPrefix(out, "tool_error:") {
		t.Fatal(out)
	}
	for _, tool := range p.requests[0].Tools {
		if strings.Contains(string(tool.Parameters), `"decision"`) {
			t.Fatal(tool)
		}
	}
}
