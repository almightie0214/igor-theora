package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func cardJSON(cards Cards) string { data, _ := json.Marshal(cards); return string(data) }

func TestRetroCardsValidation(t *testing.T) {
	t.Parallel()
	valid := Card{Title: "Waiting is visible", Problem: "Wait 12 minutes", Improvement: "Show pending answers", Effect: "Reduce waiting minutes", Proposal: "Task: show pending answers with tests", Evidence: []Evidence{{Metric: "wait", Value: 12.34}}}
	values := map[string]float64{"wait": 12.34}
	for name, change := range map[string]func(*Card){
		"unknown metric": func(c *Card) { c.Evidence = []Evidence{{Metric: "absent", Value: 12.34}} },
		"wrong value":    func(c *Card) { c.Evidence = []Evidence{{Metric: "wait", Value: 12.35}} },
		"empty evidence": func(c *Card) { c.Evidence = []Evidence{} },
		"long title":     func(c *Card) { c.Title = strings.Repeat("제", 81) },
		"empty problem":  func(c *Card) { c.Problem = "" },
		"long proposal":  func(c *Card) { c.Proposal = strings.Repeat("가", 6001) },
	} {
		t.Run(name, func(t *testing.T) {
			c := valid
			change(&c)
			s, p := testSpec(t, response(call("submit_cards", cardJSON(Cards{Cards: []Card{c}}))), response(call("submit_cards", cardJSON(Cards{Cards: []Card{valid}}))))
			s.Role = "retro"
			s.CheckCards = func(cards []Card) error { return ValidateCards(cards, values) }
			r, err := Run(t.Context(), s)
			if err != nil || r.Cards == nil || len(r.Cards.Cards) != 1 || len(p.requests) != 2 {
				t.Fatalf("result %+v %v requests %d", r, err, len(p.requests))
			}
			out := p.requests[1].Items[len(p.requests[1].Items)-1].Output
			if !strings.HasPrefix(out, "tool_error:") {
				t.Fatalf("no validation error: %s", out)
			}
			tools := p.requests[0].Tools
			if len(tools) != 4 || tools[3].Name != "submit_cards" {
				t.Fatalf("tools %+v", tools)
			}
		})
	}
	if err := ValidateCards([]Card{valid, valid, valid, valid, valid, valid}, values); err == nil {
		t.Fatal("accepted six")
	}
	s, p := testSpec(t, response(call("submit_cards", `{"cards":[]}`)))
	s.Role = "retro"
	s.CheckCards = func(cards []Card) error { return ValidateCards(cards, values) }
	r, err := Run(t.Context(), s)
	if err != nil || r.Cards == nil || len(r.Cards.Cards) != 0 || len(p.requests) != 1 {
		t.Fatalf("empty %+v %v", r, err)
	}
	for _, name := range []string{"write_file", "edit_file", "delete_file", "run", "read_output", "submit", "ask_user", "reply"} {
		if toolAvailable("retro", name) {
			t.Fatalf("retro has %s", name)
		}
	}
}
