package agent

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

type Evidence struct {
	Metric string  `json:"metric"`
	Value  float64 `json:"value"`
}
type Card struct {
	Title       string     `json:"title"`
	Problem     string     `json:"problem"`
	Improvement string     `json:"improvement"`
	Effect      string     `json:"effect"`
	Evidence    []Evidence `json:"evidence"`
	Proposal    string     `json:"proposal"`
}
type Cards struct {
	Cards []Card `json:"cards"`
}

const retroToolInstructions = "Use read_file, list_dir and search in the detached read-only worktree. Never access .git or .theora. End with submit_cards({cards:[...]}); 0 to 5 cards, each with title, problem, improvement, effect, evidence [{metric,value}] and proposal. Evidence must match the input Metrics. tool_error means fix the cards and submit again. No write, command, registration or ask_user tools are available."

// Presence matters when the measured value is zero; an omitted or null
// value must not become a valid zero-valued claim during JSON decoding.
func checkCardInput(text string) error {
	var input struct {
		Cards *[]struct {
			Evidence []struct {
				Value *float64 `json:"value"`
			} `json:"evidence"`
		} `json:"cards"`
	}
	if err := json.Unmarshal([]byte(text), &input); err != nil {
		return err
	}
	if input.Cards == nil {
		return fmt.Errorf("cards must be an array")
	}
	for _, card := range *input.Cards {
		for _, evidence := range card.Evidence {
			if evidence.Value == nil {
				return fmt.Errorf("evidence.value must be a number")
			}
		}
	}
	return nil
}

func retroSchema() codex.ToolSpec {
	evidence := object("metric value", map[string]any{"metric": field("string"), "value": field("number")})
	card := object("title problem improvement effect evidence proposal", map[string]any{"title": field("string"), "problem": field("string"), "improvement": field("string"), "effect": field("string"), "evidence": array(evidence), "proposal": field("string")})
	return toolSchema("submit_cards", "Submit 0–5 evidence-backed improvement cards.", "cards", map[string]any{"cards": array(card)})
}

// ValidateCards binds every numeric claim to this run's input, not current metrics.
func ValidateCards(cards []Card, values map[string]float64) error {
	if len(cards) > 5 {
		return fmt.Errorf("at most 5 cards")
	}
	for i, c := range cards {
		for _, f := range []struct {
			name, text string
			max        int
		}{{"title", c.Title, 80}, {"problem", c.Problem, 300}, {"improvement", c.Improvement, 300}, {"effect", c.Effect, 300}, {"proposal", c.Proposal, 6000}} {
			n := utf8.RuneCountInString(f.text)
			if strings.TrimSpace(f.text) == "" || n > f.max {
				return fmt.Errorf("card %d %s requires 1–%d characters", i+1, f.name, f.max)
			}
		}
		if len(c.Evidence) < 1 || len(c.Evidence) > 10 {
			return fmt.Errorf("card %d evidence requires 1–10 entries", i+1)
		}
		for _, ev := range c.Evidence {
			v, ok := values[ev.Metric]
			if !ok || math.IsNaN(ev.Value) || math.IsInf(ev.Value, 0) || math.Round(v*100) != math.Round(ev.Value*100) {
				return fmt.Errorf("card %d evidence %q must match input Metrics to two decimals", i+1, ev.Metric)
			}
		}
	}
	return nil
}

func (l *loop) retroCall(call codex.Item) (bool, string, error) {
	if call.Name != "submit_cards" {
		return false, "", nil
	}
	var value Cards
	if err := decodeArguments(call.Arguments, &value); err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	if value.Cards == nil {
		return false, "tool_error: cards must be an array", nil
	}
	if err := checkCardInput(call.Arguments); err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	if l.spec.CheckCards == nil {
		return false, "tool_error: input Metrics validator is required", nil
	}
	if err := l.spec.CheckCards(value.Cards); err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	l.result.Kind, l.result.Cards = "submit_cards", &value
	return true, "cards submitted", nil
}
