package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRetroCardRequiredValues(t *testing.T) {
	t.Parallel()
	valid := Card{Title: "Title", Problem: "Problem", Improvement: "Improve", Effect: "Effect", Proposal: "Task draft", Evidence: []Evidence{{Metric: "tasks_done", Value: 0}}}
	b, err := json.Marshal(Cards{Cards: []Card{valid}})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{`{}`, `{"cards":null}`, strings.Replace(string(b), `,"value":0`, "", 1), strings.Replace(string(b), `"value":0`, `"value":null`, 1)} {
		t.Run(text, func(t *testing.T) {
			s, p := testSpec(t, response(call("submit_cards", text)), response(call("submit_cards", `{"cards":[]}`)))
			s.Role = "retro"
			s.CheckCards = func(cards []Card) error { return ValidateCards(cards, map[string]float64{"tasks_done": 0}) }
			result, err := Run(t.Context(), s)
			if err != nil || result.Cards == nil || len(result.Cards.Cards) != 0 || len(p.requests) != 2 {
				t.Fatalf("accepted invalid input: %+v %v requests %d", result, err, len(p.requests))
			}
			out := p.requests[1].Items[len(p.requests[1].Items)-1].Output
			if !strings.Contains(out, "tool_error:") {
				t.Fatalf("missing input error: %s", out)
			}
		})
	}
}
