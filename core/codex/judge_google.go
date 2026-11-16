package codex

import (
	"context"
	"encoding/json"
	"fmt"
)

func (j Judge) googleBatch(ctx context.Context, state any, qs []JudgeQuestion) (map[string]*float64, []RequestUsage, []byte, error) {
	questions := make(map[string]noulQuestion, len(qs))
	for i, q := range qs {
		questions[fmt.Sprintf("q%d", i)] = noulQuestion{"noul", q.Instructions, map[string]string{"true_description": q.True, "false_description": q.False}}
	}
	body, err := json.Marshal(struct {
		Model     string                  `json:"model"`
		Input     any                     `json:"input"`
		Questions map[string]noulQuestion `json:"questions"`
	}{j.Model, state, questions})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("encode judge request")
	}
	data, usage, err := j.post(ctx, body, false)
	if err != nil {
		return nil, usage, data, err
	}
	var response struct {
		Answers map[string]struct {
			Noul *float64 `json:"noul"`
		} `json:"answers"`
		Usage struct {
			InputTokens *int `json:"total_input_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &response) != nil {
		return nil, usage, data, j.responseError("invalid JSON", data)
	}
	values := make(map[string]*float64, len(qs))
	for i, q := range qs {
		values[q.ID] = response.Answers[fmt.Sprintf("q%d", i)].Noul
	}
	if response.Usage.InputTokens != nil {
		usage[0].Usage.Input, usage[0].Usage.Known.Input = *response.Usage.InputTokens, true
	}
	return values, usage, data, nil
}
