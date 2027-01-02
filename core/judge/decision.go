package judge

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Google numbers the questions and expects the trusted state as a JSON string.
// Sorting gives a stable correspondence between question IDs and q0, q1, ...
func googleBody(model string, state any, q map[string]question, ids []string) ([]byte, error) {
	input, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	questions := make(map[string]question, len(q))
	for i, id := range ids {
		v := q[id]
		v.Criteria = map[string]string{"true_description": v.Criteria["true"], "false_description": v.Criteria["false"]}
		questions["q"+strconv.Itoa(i)] = v
	}
	return json.Marshal(map[string]any{"model": model, "input": string(input), "questions": questions})
}

func (c Checker) decision(ctx context.Context, target config.Target, state any, q map[string]question) (scores, error) {
	ids := slices.Sorted(maps.Keys(q))
	for {
		var body []byte
		var err error
		switch target.Provider {
		case "google":
			body, err = googleBody(target.Model, state, q, ids)
		case "typesafe":
			body, err = json.Marshal(map[string]any{"state": state, "model": target.Model, "questions": q})
		default:
			return nil, lang.Errorf("지원하지 않는 허락 판단 형식: %s", target.Provider)
		}
		if err != nil {
			return nil, lang.Errorf("허락 판단 입력 오류")
		}
		data, account, err := c.Roles.Decision(ctx, target, body, func(data []byte) codex.Usage { _, u, _ := decisionScores(target.Provider, data, q, ids); return u })
		if err == nil {
			var values scores
			var usage codex.Usage
			values, usage, err = decisionScores(target.Provider, data, q, ids)
			if c.Usage != nil && usage != (codex.Usage{}) {
				if e := c.Usage(codex.Response{Provider: target.Provider, Model: target.Model, Account: account, Usage: usage}); e != nil {
					return nil, lang.Errorf("토큰 수 기록 실패: %w", e)
				}
			}
			if err == nil {
				return values, nil
			}
		}
		if target.Provider != "typesafe" || target.Model == "jev-latest" || ctx.Err() != nil || account == "" {
			return nil, err
		}
		target.Model = "jev-latest"
	}
}

func decisionScores(id string, data []byte, q map[string]question, ids []string) (scores, codex.Usage, error) {
	var result struct {
		Answers map[string]struct {
			Noul *float64 `json:"noul"`
		}
		Usage struct {
			Input  *int `json:"input_tokens"`
			Output *int `json:"output_tokens"`
			Total  *int `json:"total_input_tokens"`
		}
	}
	var usage codex.Usage
	if json.Unmarshal(data, &result) != nil {
		return nil, usage, lang.Errorf("허락 판단 응답 형식 오류")
	}
	values := scores{}
	switch id {
	case "google":
		// Its answer is paid by the input alone and has no output to count.
		result.Usage.Input, result.Usage.Output = result.Usage.Total, new(int)
		for i, id := range ids {
			values[id] = result.Answers["q"+strconv.Itoa(i)].Noul
		}
	case "typesafe":
		for id, answer := range result.Answers {
			values[id] = answer.Noul
		}
	default:
		return nil, usage, lang.Errorf("지원하지 않는 허락 판단 형식: %s", id)
	}
	if v := result.Usage.Input; v != nil {
		usage.Input, usage.Known.Input = *v, true
	}
	if v := result.Usage.Output; v != nil {
		usage.Output, usage.Known.Output = *v, true
	}
	if !values.valid(q) {
		return nil, usage, lang.Errorf("허락 판단 응답 형식 오류")
	}
	return values, usage, nil
}
