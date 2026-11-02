package engine

import (
	"encoding/json"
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
