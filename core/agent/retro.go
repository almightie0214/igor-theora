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

const retroToolInstructions = "read_file·list_dir·search의 상대 경로는 분리된 읽기 전용 worktree 기준이며 부모 탐색·.git·.theora 조각과 밖 링크는 거부한다. 절대 경로는 링크를 푼 실제 경로의 밖 자료를 읽되 ~/.theora/secrets/(링크 포함)는 거부한다. ~/.theora/config/ 등 나머지 밖 경로는 읽는다. 절대 목록은 이름을 거르지 않고 절대 검색은 Git checkout의 목록을 쓴다. 비밀 디렉터리 검색 루트는 Git 실행 전에 거부하고 비밀 대상을 가리키는 후보는 제외하여 개수를 표시한다. Task에 필요한 밖 자료만 읽는다. 허용된 자격 파일을 포함해 읽은 내용은 가림 없이 모델 대화·이벤트와 그 결과를 담은 요청 기록에 남는다. End with submit_cards({cards:[...]}); 0 to 5 cards, each with title, problem, improvement, effect, evidence [{metric,value}] and proposal. Evidence must match the input Metrics. tool_error means fix the cards and submit again. No write, command, registration or ask_user tools are available."

// Missing values must not become valid claims of a measured zero.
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
