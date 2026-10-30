package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

type Decision struct {
	Situation      string   `json:"situation"`
	Choice         string   `json:"choice"`
	Reason         string   `json:"reason"`
	Paths          []string `json:"paths,omitempty"`
	SourceDecision string   `json:"source_decision,omitempty"`
	SourceInput    string   `json:"source_input,omitempty"`
}

func decisionSchema() codex.ToolSpec {
	return toolSchema("record_decision", "Record an implementation decision without ending the run.", "situation choice reason", map[string]any{
		"situation": field("string"), "choice": field("string"), "reason": field("string"), "paths": array(field("string")),
		"source_decision": decisionReferenceSchema(), "source_input": decisionInputSchema(),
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
	if rejected, ok := err.(*InputError); ok {
		return false, "tool_error: " + rejected.Error(), nil
	}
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
	if err := validateDecisionReferences(fields); err != nil {
		return value, err
	}
	if err := decodeArguments(raw, &value); err != nil {
		return value, err
	}
	if value.SourceInput != "" && value.SourceDecision == "" {
		return value, errors.New("source_input requires source_decision")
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

func decisionReferenceSchema() map[string]any {
	return map[string]any{"type": "string", "pattern": "^[1-9][0-9]*$", "maxLength": 19, "description": "Actual source decision event ID (D number without D), not an advisor request ID. Positive int64 decimal string without leading zeros; do not infer a decision from a numeric request ID."}
}

func decisionInputSchema() map[string]any {
	schema := decisionReferenceSchema()
	schema["description"] = "Task input ID produced and delivered for source_decision through a verified source chain, including a reviewer answer to a question explicitly linked to that D. Positive int64 decimal string without leading zeros. Requires source_decision; do not guess missing source links or treat a reviewer answer as human approval."
	return schema
}

func validateDecisionReferences(fields map[string]json.RawMessage) error {
	for name, raw := range fields {
		// Match encoding/json's Unicode folding so aliases cannot bypass raw-value checks.
		if !strings.EqualFold(name, "source_decision") && !strings.EqualFold(name, "source_input") {
			continue
		}
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return fmt.Errorf("%s must be a positive int64 decimal string", name)
		}
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 1 || strconv.FormatInt(n, 10) != value {
			return fmt.Errorf("%s must be a positive int64 decimal string without leading zeros", name)
		}
	}
	return nil
}
