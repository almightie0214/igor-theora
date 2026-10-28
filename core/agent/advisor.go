package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

type AdviceRequest struct {
	ID         int64
	Kind, Body string
}

type Advice struct {
	RequestID   int64  `json:"request_id"`
	Verdict     string `json:"verdict"`
	Summary     string `json:"summary"`
	Instruction string `json:"instruction"`
	Reason      string `json:"reason"`
}

func (l *loop) askReviewer(ctx context.Context, call codex.Item) (bool, string, error) {
	var value Question
	err := decodeArguments(call.Arguments, &value)
	if err == nil && (strings.TrimSpace(value.Question) == "" || utf8.RuneCountInString(value.Question) > 2000) {
		err = errors.New("question must contain 1-2000 characters")
	}
	if err == nil && strings.TrimSpace(call.CallID) == "" {
		err = errors.New("call ID is required")
	}
	if err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	id, err := l.spec.AskReviewer(ctx, call.CallID, value)
	if err != nil {
		return false, "", err
	}
	return false, fmt.Sprintf("검토자 요청 %d를 접수했다. 다른 작업을 계속하라. 답은 Task 입력으로 전달된다.", id), nil
}

func adviceSchema() codex.ToolSpec {
	return toolSchema("submit_advice", "Finish this request's read-only judgment. Decisions use ok or redirect (instruction required); questions use answer (summary and instruction required) or human (summary, instruction and reason required). Invalid submissions continue this child run.", "request_id verdict", map[string]any{
		"request_id": field("integer"), "verdict": map[string]any{"type": "string", "enum": []string{"ok", "redirect", "answer", "human"}},
		"summary": field("string"), "instruction": field("string"), "reason": field("string"),
	})
}

func validateAdviceRequest(request *AdviceRequest) error {
	if request == nil || request.ID < 1 || strings.TrimSpace(request.Body) == "" {
		return errors.New("advisor requires a positive request id and nonempty body")
	}
	if request.Kind != "decision" && request.Kind != "question" {
		return errors.New("advisor request kind must be decision or question")
	}
	return nil
}

func (l *loop) advisorCall(call codex.Item) (bool, string, error) {
	if call.Name != "submit_advice" {
		return false, "", nil
	}
	var value Advice
	err := decodeAdvice(call.Arguments, &value)
	if err == nil {
		err = validateAdvice(l.spec.AdviceRequest, value)
	}
	if err != nil {
		return false, "tool_error: submit_advice rejected: " + err.Error(), nil
	}
	l.result.Kind, l.result.Advice = "submit_advice", &value
	return true, "advice submitted", nil
}

func decodeAdvice(raw string, value *Advice) error {
	var fields map[string]json.RawMessage
	if err := decodeArguments(raw, &fields); err != nil {
		return err
	}
	for name, field := range fields {
		switch name {
		case "request_id", "verdict", "summary", "instruction", "reason":
		default:
			return fmt.Errorf("unknown argument %q", name)
		}
		if string(field) == "null" {
			return fmt.Errorf("argument %q must not be null", name)
		}
	}
	return decodeArguments(raw, value)
}

func validateAdvice(request *AdviceRequest, value Advice) error {
	if err := validateAdviceRequest(request); err != nil {
		return err
	}
	if value.RequestID != request.ID {
		return errors.New("request_id must match this advisor request")
	}
	if request.Kind == "decision" {
		if value.Verdict == "ok" || value.Verdict == "redirect" && strings.TrimSpace(value.Instruction) != "" {
			return nil
		}
		return errors.New("decision requires ok or redirect with a nonempty instruction")
	}
	if value.Verdict != "answer" && value.Verdict != "human" {
		return errors.New("question requires answer or human")
	}
	if strings.TrimSpace(value.Summary) == "" || strings.TrimSpace(value.Instruction) == "" {
		return errors.New("question requires a nonempty summary and instruction")
	}
	if value.Verdict == "human" && strings.TrimSpace(value.Reason) == "" {
		return errors.New("human requires a nonempty reason")
	}
	return nil
}
