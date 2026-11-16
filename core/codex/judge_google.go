package codex

import (
	"context"
	"encoding/json"
	"fmt"
)

func (j Judge) googleBatch(ctx context.Context, state any, qs []JudgeQuestion) (map[string]*float64, Usage, []byte, error) {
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
		return nil, Usage{}, nil, fmt.Errorf("encode judge request")
	}
	data, err := j.post(ctx, body, false)
	if err != nil {
		return nil, Usage{}, data, err
	}
	var response struct {
		Answers map[string]struct {
			Noul *float64 `json:"noul"`
		} `json:"answers"`
		Usage struct {
			InputTokens int `json:"total_input_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &response) != nil {
		return nil, Usage{}, data, j.responseError("invalid JSON", data)
	}
	values := make(map[string]*float64, len(qs))
	for i, q := range qs {
		values[q.ID] = response.Answers[fmt.Sprintf("q%d", i)].Noul
	}
	return values, Usage{Input: response.Usage.InputTokens}, data, nil
}
