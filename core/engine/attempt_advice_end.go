package engine

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/store"
)

type attemptEnd struct {
	MaxFixRounds   int  `json:"max_fix_rounds"`
	OrdinaryRounds int  `json:"ordinary_rounds"`
	Consuming      bool `json:"consuming"`
}

func attemptEndResult(data []byte, end *attemptEnd) ([]byte, error) {
	if end == nil {
		return data, nil
	}
	var result map[string]json.RawMessage
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	if result == nil {
		result = map[string]json.RawMessage{}
	}
	result["attempt_end"], _ = json.Marshal(end)
	return json.Marshal(result)
}

func (e *Engine) attemptAdviceRound(ctx context.Context, run store.Run, before []store.Run) (bool, error) {
	events, err := e.deps.Store.Events(ctx, run.ID)
	if err != nil {
		return false, err
	}
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Advice *struct {
				Source  int64  `json:"source_run"`
				Goal    string `json:"goal"`
				Task    string `json:"task"`
				Attempt int    `json:"attempt"`
			} `json:"attempt_advice"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return false, err
		}
		if note.Advice != nil {
			value := note.Advice
			if value.Source != run.ID || value.Goal != run.GoalID || value.Task != run.TaskID || value.Attempt != run.Attempt {
				return false, fmt.Errorf("attempt advice source identity changed")
			}
			return false, nil
		}
	}
	var result struct {
		End *attemptEnd `json:"attempt_end"`
	}
	if err := json.Unmarshal(normalizeResult(run.Result), &result); err != nil {
		return false, err
	}
	ordinary, _ := roundCounts(taskAttemptRuns(append([]store.Run(nil), before...)), run.Round)
	end := result.End
	if end == nil || end.MaxFixRounds < 1 || end.OrdinaryRounds != ordinary || end.Consuming != (ordinary >= end.MaxFixRounds) {
		return false, fmt.Errorf("run %d missing or invalid terminal round decision", run.ID)
	}
	return !end.Consuming, nil
}
