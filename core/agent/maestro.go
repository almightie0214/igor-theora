package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

type MaestroResult struct {
	Action      string        `json:"action"`
	Text        string        `json:"text,omitempty"`
	Reason      string        `json:"reason,omitempty"`
	To          string        `json:"to,omitempty"`
	DraftAction *DraftAction  `json:"draft_action,omitempty"`
	Decision    *DesignChoice `json:"decision,omitempty"`
}

const maestroToolInstructions = "Use the provided JSON tools. Paths are relative to your worktree; never access .git or .theora. Only read_file, list_dir and search read files; there is no run or writing tool. add_goal and update_goal continue the run. End with answer, grant_budget, retry, close_goal, reply or escalate. A rejected action returns a tool error and does not end the run."

func (l *loop) maestroValues(call codex.Item, key string) (string, string, error) {
	if call.Name != "escalate" {
		value, err := parseMaestroArgument(call.Arguments, key, call.Name == "retry")
		return value, "", err
	}
	var args struct {
		Reason string          `json:"reason"`
		To     json.RawMessage `json:"to,omitempty"`
	}
	if err := decodeArguments(call.Arguments, &args); err != nil {
		return "", "", err
	}
	to := "human"
	if args.To != nil {
		to = ""
		if err := json.Unmarshal(args.To, &to); err != nil {
			return "", "", fmt.Errorf("destination must be a string: %w", err)
		}
	}
	if to != "human" {
		return "", "", errors.New("invalid escalation destination")
	}
	if strings.TrimSpace(args.Reason) == "" {
		return "", "", errors.New("reason must not be empty")
	}
	return args.Reason, to, nil
}

func maestroSchemas() []codex.ToolSpec {
	return []codex.ToolSpec{
		toolSchema("answer", "Answer this Task's question and end the run.", "text", map[string]any{"text": field("string")}),
		toolSchema("retry", "Retry this Task with optional direction and end the run; the engine enforces the two-retry cap.", "", map[string]any{"reason": field("string")}),
		toolSchema("grant_budget", "Approve the recorded code-size overage of a line_budget blocked gate, or grant one more base token/time budget to a budget_exhausted blocked implement attempt, and end the run.", "reason", map[string]any{"reason": field("string")}),
		toolSchema("close_goal", "Close this Goal with a reason and end the run.", "reason", map[string]any{"reason": field("string")}),
		toolSchema("reply", "Reply to the human without changing state and end the run.", "text", map[string]any{"text": field("string")}),
		toolSchema("escalate", "Explain what the human must decide or do and end the run.", "reason", map[string]any{"reason": field("string"), "to": map[string]any{"type": "string", "enum": []string{"human"}}}),
		toolSchema("add_goal", "Register a Goal object; continue the run on success or error.", "goal", map[string]any{"goal": field("object")}),
		toolSchema("update_goal", "Apply a Goal patch {id, goal?, add?, update?}; continue the run on success or error.", "goal", map[string]any{"goal": field("object")}),
	}
}

func specTools(s Spec) []codex.ToolSpec {
	tools := toolSpecs(s.Role, s.AcceptsChoices)
	if s.Role == "designer" && s.AnswerTask != nil {
		tools = append(tools, taskAnswerSchema())
	}
	if s.Look != nil && s.Role != "advisor" {
		tools = append(tools, lookSchema())
	}
	if len(s.Skills) > 0 && s.Role != "advisor" {
		tools = append(tools, skillSchema(s.Skills))
	}
	if s.MCP != nil && s.Role != "advisor" {
		tools = append(tools, s.MCP.Tools()...)
	}
	visible := tools[:0]
	for _, tool := range tools {
		if slices.Contains(s.Without, tool.Name) || s.unavailableTool(tool.Name) {
			continue
		}
		visible = append(visible, tool)
	}
	return visible
}

func (s Spec) unavailableTool(name string) bool {
	switch name {
	case "ask_reviewer":
		return s.AskReviewer == nil || s.Lane
	case "delegate":
		return s.Delegate == nil
	case "record_decision":
		return s.RecordDecision == nil
	case "ask_user":
		return s.Lane
	}
	return false
}

func (l *loop) hasTool(name string) bool {
	for _, tool := range l.frame.Tools {
		if tool.Name == name {
			return true
		}
	}
	return false
}

func (l *loop) acceptTerminal(ctx context.Context, call codex.Item) (bool, string, error) {
	if l.spec.Role == "implementer" && call.Name == "ask_reviewer" {
		return l.askReviewer(ctx, call)
	}
	if l.spec.Role == "implementer" && call.Name == "record_decision" {
		return l.recordDecision(ctx, call)
	}
	if l.spec.Role == "implementer" && (call.Name == "save_skill" || call.Name == "save_tool") {
		return l.saveAsset(call)
	}
	if call.Name == "skill" && len(l.spec.Skills) > 0 {
		return false, loadSkill(l.spec.Skills, call.Arguments), nil
	}
	return l.dispatchTerminal(ctx, call)
}

func (l *loop) maestroCall(call codex.Item) (bool, string, error) {
	key, known := maestroArgument(call.Name)
	if !known {
		return false, "", nil
	}
	value, to, err := l.maestroValues(call, key)
	if err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	if call.Name != "retry" && key != "" && value == "" {
		return false, "tool_error: argument must not be empty", nil
	}
	result := MaestroResult{Action: call.Name, To: to}
	if key == "text" {
		result.Text = value
	}
	if key == "reason" {
		result.Reason = value
	}
	err = l.maestroAction(call.Name, value)
	if err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	if key == "goal" {
		return false, "ok", nil
	}
	l.result.Kind, l.result.Maestro = call.Name, &result
	return true, "ok", nil
}

func maestroArgument(name string) (string, bool) {
	switch name {
	case "answer", "reply":
		return "text", true
	case "close_goal", "escalate", "grant_budget", "retry":
		return "reason", true
	case "add_goal", "update_goal":
		return "goal", true
	}
	return "", false
}

func parseMaestroArgument(raw, key string, optional ...bool) (string, error) {
	var args map[string]json.RawMessage
	if err := decodeArguments(raw, &args); err != nil {
		return "", err
	}
	for name := range args {
		if name != key || key == "" {
			return "", fmt.Errorf("unknown argument %q", name)
		}
	}
	if key == "" {
		return "", nil
	}
	value, ok := args[key]
	if !ok && len(optional) > 0 && optional[0] {
		return "", nil
	}
	if !ok || string(value) == "null" {
		return "", fmt.Errorf("argument %q is required and must not be null", key)
	}
	if key == "goal" {
		var goal map[string]json.RawMessage
		if err := json.Unmarshal(value, &goal); err != nil {
			return "", fmt.Errorf("goal must be a JSON object: %w", err)
		}
		return string(value), nil
	}
	var text string
	if err := json.Unmarshal(value, &text); err != nil {
		return "", fmt.Errorf("argument %q must be a string: %w", key, err)
	}
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("argument %q must not be empty", key)
	}
	return text, nil
}

func (l *loop) maestroAction(name, value string) error {
	switch name {
	case "reply", "escalate":
		return nil
	}
	if l.spec.Actions == nil {
		return errors.New("Maestro actions are unavailable")
	}
	switch name {
	case "answer":
		return l.spec.Actions.Answer(value)
	case "retry":
		return l.spec.Actions.Retry(value)
	case "grant_budget":
		return l.spec.Actions.GrantBudget(value)
	case "close_goal":
		return l.spec.Actions.CloseGoal(value)
	case "add_goal":
		return l.spec.Actions.AddGoal([]byte(value))
	case "update_goal":
		return l.spec.Actions.UpdateGoal([]byte(value))
	}
	return fmt.Errorf("unknown Maestro action %q", name)
}
