package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

type Decision struct {
	Situation string   `json:"situation"`
	Choice    string   `json:"choice"`
	Reason    string   `json:"reason"`
	Paths     []string `json:"paths,omitempty"`
}

func decisionSchema() codex.ToolSpec {
	return toolSchema("record_decision", "Record an implementation decision without ending the run.", "situation choice reason", map[string]any{
		"situation": field("string"), "choice": field("string"), "reason": field("string"), "paths": array(field("string")),
	})
}

func (l *loop) recordDecision(ctx context.Context, call codex.Item) (bool, string, error) {
	value, err := parseDecision(call.Arguments)
	if err == nil && strings.TrimSpace(call.CallID) == "" {
		err = errors.New("call ID is required")
	}
	if err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	if l.spec.RecordDecision == nil {
		return false, "tool_error: decision recording is unavailable", nil
	}
	out, err := l.spec.RecordDecision(ctx, call.CallID, value)
	if err != nil {
		return false, "", err
	}
	return false, out, nil
}

func parseDecision(raw string) (Decision, error) {
	var fields map[string]json.RawMessage
	var value Decision
	if err := decodeArguments(raw, &fields); err != nil {
		return value, err
	}
	for key, data := range fields {
		if string(data) == "null" {
			return value, fmt.Errorf("argument %q must not be null", key)
		}
	}
	if err := decodeArguments(raw, &value); err != nil {
		return value, err
	}
	if strings.TrimSpace(value.Situation) == "" || strings.TrimSpace(value.Choice) == "" || strings.TrimSpace(value.Reason) == "" {
		return value, errors.New("situation, choice and reason must not be empty")
	}
	for _, path := range value.Paths {
		if strings.TrimSpace(path) == "" || strings.ContainsRune(path, 0) {
			return value, errors.New("invalid decision path")
		}
	}
	if err := CheckLanePaths(value.Paths); err != nil {
		return value, err
	}
	return value, nil
}
