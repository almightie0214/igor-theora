package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

type AdviceRequest struct {
	ID         int64
	Kind, Body string
	TaskNumber int64
}

type Advice struct {
	RequestID      int64  `json:"request_id"`
	Verdict        string `json:"verdict"`
	Summary        string `json:"summary"`
	Instruction    string `json:"instruction"`
	Reason         string `json:"reason"`
	Category       string `json:"category"`
	Need           string `json:"need"`
	Recommendation string `json:"recommendation"`
	Display        string `json:"display,omitempty"`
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
	return toolSchema("submit_advice", "Finish this request's read-only judgment. Decisions use ok or redirect (instruction required); questions use answer (summary and instruction required) or human (category login/account/outcome, need, reason and recommendation required; each completed translated display line including the Task number must be at most 120 Unicode characters, without CR, LF or NUL). Invalid submissions continue this child run.", "request_id verdict", map[string]any{
		"request_id": field("integer"), "verdict": map[string]any{"type": "string", "enum": []string{"ok", "redirect", "answer", "human"}},
		"summary": field("string"), "instruction": field("string"), "reason": field("string"),
		"category": map[string]any{"type": "string", "enum": []string{"login", "account", "outcome"}},
		"need":     field("string"), "recommendation": field("string"),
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
		err = validateAdvice(l.spec.AdviceRequest, &value)
	}
	if err != nil {
		return false, "tool_error: submit_advice rejected: " + err.Error(), nil
	}
	l.result.Kind, l.result.Advice = "submit_advice", &value
	return true, "advice submitted", nil
}

func decodeAdvice(raw string, value *Advice) error {
	if !utf8.ValidString(raw) {
		return errors.New("arguments must be valid UTF-8")
	}
	var fields map[string]json.RawMessage
	if err := decodeArguments(raw, &fields); err != nil {
		return err
	}
	for name, field := range fields {
		switch name {
		case "request_id", "verdict", "summary", "instruction", "reason", "category", "need", "recommendation":
		default:
			return fmt.Errorf("unknown argument %q", name)
		}
		if string(field) == "null" {
			return fmt.Errorf("argument %q must not be null", name)
		}
	}
	return decodeArguments(raw, value)
}

func validateAdvice(request *AdviceRequest, value *Advice) error {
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
	if value.Verdict == "human" {
		body, err := TaskQuestionBody(lang.Current(), request.TaskNumber, *value)
		value.Display = body
		return err
	}
	if strings.TrimSpace(value.Summary) == "" || strings.TrimSpace(value.Instruction) == "" {
		return errors.New("question requires a nonempty summary and instruction")
	}
	return nil
}

func TaskQuestionBody(language string, number int64, value Advice) (string, error) {
	if number < 1 {
		return "", errors.New("Task number must be positive")
	}
	switch value.Category {
	case "login", "account", "outcome":
	default:
		return "", errors.New("human category must be login, account or outcome")
	}
	for _, text := range []string{value.Need, value.Reason, value.Recommendation} {
		if !utf8.ValidString(text) || strings.TrimSpace(text) == "" || strings.ContainsAny(text, "\r\n\x00") {
			return "", errors.New("human need, reason and recommendation must be nonblank UTF-8 lines without CR, LF or NUL")
		}
	}
	lines := []string{
		fmt.Sprintf(lang.Text(language, "T-%d · 필요: %s"), number, value.Need),
		fmt.Sprintf(lang.Text(language, "이유: %s"), value.Reason),
		fmt.Sprintf(lang.Text(language, "추천: %s"), value.Recommendation),
	}
	for _, line := range lines {
		if utf8.RuneCountInString(line) > 120 {
			return "", errors.New("each completed human question line must be at most 120 Unicode characters")
		}
	}
	return strings.Join(lines, "\n"), nil
}
