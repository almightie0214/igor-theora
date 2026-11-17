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

type ReviewQuestion struct {
	Question       string   `json:"question"`
	Context        string   `json:"context,omitempty"`
	SourceDecision string   `json:"source_decision,omitempty"`
	Paths          []string `json:"paths,omitempty"`
}

type ClaimHeld struct {
	Holders []string
}

func (e *ClaimHeld) Error() string {
	return fmt.Sprintf("요청한 경로를 %s가 쓰고 있어 검토자 요청을 만들지 않았다. 엔진이 이 attempt를 끝내고 그 Task가 끝난 뒤 새 base에서 다시 시작한다. 더 바꾸거나 submit하지 말라.", strings.Join(e.Holders, ", "))
}

type AdviceRequest struct {
	ID         int64
	Kind, Body string
	TaskNumber int64
}

type Advice struct {
	RequestID      int64           `json:"request_id"`
	Verdict        string          `json:"verdict"`
	Summary        string          `json:"summary"`
	Instruction    string          `json:"instruction"`
	Reason         string          `json:"reason"`
	Category       string          `json:"category"`
	Need           string          `json:"need"`
	Recommendation string          `json:"recommendation"`
	Display        string          `json:"display,omitempty"`
	CallID         string          `json:"call_id,omitempty"`
	Split          json.RawMessage `json:"split,omitempty"`
}

func (l *loop) askReviewer(ctx context.Context, call codex.Item) (bool, string, error) {
	var value ReviewQuestion
	var fields map[string]json.RawMessage
	err := decodeArguments(call.Arguments, &fields)
	if err == nil {
		err = validateDecisionReferences(fields)
	}
	if err == nil {
		err = decodeArguments(call.Arguments, &value)
	}
	if err == nil && (strings.TrimSpace(value.Question) == "" || utf8.RuneCountInString(value.Question) > 2000) {
		err = errors.New("question must contain 1-2000 characters")
	}
	if err == nil {
		err = validateQuestionPaths(value.Paths)
	}
	if err == nil && strings.TrimSpace(call.CallID) == "" {
		err = errors.New("call ID is required")
	}
	if err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	id, err := l.spec.AskReviewer(ctx, call.CallID, value)
	if held, ok := err.(*ClaimHeld); ok {
		return false, held.Error(), nil
	}
	if rejected, ok := err.(*InputError); ok {
		return false, "tool_error: " + rejected.Error(), nil
	}
	if err != nil {
		return false, "", err
	}
	return false, fmt.Sprintf("검토자 요청 %d를 접수했다. 다른 작업을 계속하라. 답은 Task 입력으로 전달된다.", id), nil
}

func validateQuestionPaths(paths []string) error {
	if len(paths) > 16 {
		return errors.New("paths requires at most 16 paths")
	}
	for _, path := range paths {
		if strings.TrimSpace(path) == "" || strings.ContainsRune(path, 0) || len(path) > 200 {
			return errors.New("each path must contain 1-200 bytes without NUL")
		}
	}
	return CheckLanePaths(paths)
}

func adviceSchema() codex.ToolSpec {
	return toolSchema("submit_advice", "Finish this request's read-only judgment. Decisions use ok or redirect (instruction required); failures use split only (reason and instruction required, with tasks and integration_spec); questions use answer (summary and instruction required) or human (category login/account/outcome, need, reason and recommendation required; each completed translated display line including the Task number must be at most 120 Unicode characters, without CR, LF or NUL). Invalid submissions continue this child run.", "request_id verdict", map[string]any{
		"request_id": field("integer"), "verdict": map[string]any{"type": "string", "enum": []string{"ok", "redirect", "answer", "human", "split"}},
		"summary": field("string"), "instruction": field("string"), "reason": field("string"),
		"category": map[string]any{"type": "string", "enum": []string{"login", "account", "outcome"}},
		"need":     field("string"), "recommendation": field("string"),
		"split": adviceSplitSchema(),
	})
}

func validateAdviceRequest(request *AdviceRequest) error {
	if request == nil || request.ID < 1 || strings.TrimSpace(request.Body) == "" {
		return errors.New("advisor requires a positive request id and nonempty body")
	}
	if request.Kind != "decision" && request.Kind != "question" && request.Kind != "failure" {
		return errors.New("advisor request kind must be decision, question or failure")
	}
	return nil
}

func (l *loop) advisorCall(ctx context.Context, call codex.Item) (bool, string, error) {
	if call.Name != "submit_advice" {
		return false, "", nil
	}
	var value Advice
	err := decodeAdvice(call.Arguments, &value)
	if err == nil && strings.TrimSpace(call.CallID) == "" {
		err = errors.New("call ID is required")
	}
	if err == nil {
		err = validateAdvice(l.spec.AdviceRequest, &value)
	}
	if err != nil {
		return false, "tool_error: submit_advice rejected: " + err.Error(), nil
	}
	value.CallID = call.CallID
	if l.spec.CheckAdvice != nil {
		notice, err := l.spec.CheckAdvice(ctx, value)
		if err != nil {
			return false, "", err
		}
		if notice != "" {
			return false, "tool_error: submit_advice rejected: " + notice, nil
		}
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
		case "request_id", "verdict", "summary", "instruction", "reason", "category", "need", "recommendation", "split":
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
	if value.Split != nil && (request.Kind != "failure" || value.Verdict != "split") {
		return errors.New("split is only valid for a failure split verdict")
	}
	if request.Kind == "failure" {
		return validateFailureAdvice(value)
	}
	if request.Kind == "decision" {
		if value.Verdict == "ok" || value.Verdict == "redirect" && strings.TrimSpace(value.Instruction) != "" {
			return nil
		}
		return errors.New("decision requires ok or redirect with a nonempty instruction")
	}
	return validateQuestionAdvice(request, value)
}

func validateQuestionAdvice(request *AdviceRequest, value *Advice) error {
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

func adviceSplitSchema() map[string]any {
	return object("tasks integration_spec", map[string]any{
		"tasks": array(taskSchema()), "integration_spec": field("string"),
	})
}

func validateFailureAdvice(value *Advice) error {
	if value.Verdict != "split" {
		return errors.New("failure requires split")
	}
	if strings.TrimSpace(value.Reason) == "" || strings.TrimSpace(value.Instruction) == "" {
		return errors.New("failure requires a nonempty reason and instruction")
	}
	return validateAdviceSplit(value.Split)
}

func validateAdviceSplit(raw json.RawMessage) error {
	var split struct {
		Tasks []struct {
			ID      string     `json:"id"`
			Title   string     `json:"title"`
			Spec    string     `json:"spec"`
			Deps    []string   `json:"deps"`
			Touches []string   `json:"touches"`
			Allowed []string   `json:"allowed"`
			Checks  [][]string `json:"checks"`
			Brief   *struct {
				Why  string `json:"why"`
				What string `json:"what"`
				How  string `json:"how"`
			} `json:"brief"`
		} `json:"tasks"`
		IntegrationSpec string `json:"integration_spec"`
	}
	if err := decodeArguments(string(raw), &split); err != nil {
		return fmt.Errorf("split: %w", err)
	}
	if len(split.Tasks) == 0 || strings.TrimSpace(split.IntegrationSpec) == "" {
		return errors.New("split requires nonempty tasks and integration_spec")
	}
	for _, task := range split.Tasks {
		if strings.TrimSpace(task.ID) == "" || strings.TrimSpace(task.Title) == "" || strings.TrimSpace(task.Spec) == "" || len(task.Touches) == 0 {
			return errors.New("split tasks require nonempty id, title, spec and touches")
		}
		for _, list := range [][]string{task.Deps, task.Touches, task.Allowed} {
			for _, text := range list {
				if strings.TrimSpace(text) == "" {
					return errors.New("split task lists must not contain blank values")
				}
			}
		}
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
