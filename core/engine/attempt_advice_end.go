package engine

import (
	"encoding/json"
)

type attemptEnd struct {
	Loop     string `json:"loop"`
	Evidence any    `json:"evidence"`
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
