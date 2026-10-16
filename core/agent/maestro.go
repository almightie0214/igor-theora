package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

// MaestroResult records the successful terminal tool and its arguments.
type MaestroResult struct {
	Action      string        `json:"action"`
	Text        string        `json:"text,omitempty"`
	Reason      string        `json:"reason,omitempty"`
	To          string        `json:"to,omitempty"`
	DraftAction *DraftAction  `json:"draft_action,omitempty"`
	Decision    *DesignChoice `json:"decision,omitempty"`
}

const maestroToolInstructions = "Use the provided JSON tools. Paths are relative to your worktree; never access .git or .theora. Only read_file, list_dir and search read files; there is no run or writing tool. add_goal, update_goal and request_run continue the run. After request_run, end with escalate explicitly to human. End with answer, grant_budget, retry, close_goal, reply or escalate; restart is available only in MaestroOnce mode. A rejected action returns a tool error and does not end the run."

const consultToolInstructions = "Use the provided JSON tools. Paths are relative to your worktree; never access .git or .theora. Only read_file, list_dir and search read files. Decide from the Goal design's intent. If the registered Goal needs changes, use update_goal then reply with the decision, design section and Maestro's next actions. End with exactly one reply or escalate. Escalate only to human for a user's decision or environment issue. No skills, drafts, writing or run tools are available. Rejected tools return tool_error and continue the run."

func escalateSchema(enabled bool) codex.ToolSpec {
	destinations := []string{"human"}
	if enabled {
		destinations = append(destinations, "designer")
	}
	return toolSchema("escalate", "Explain what the destination must decide or do and end the run.", "reason", map[string]any{"reason": field("string"), "to": map[string]any{"type": "string", "enum": destinations}})
}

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
	if l.spec.ConsultEnabled && !l.spec.Consult {
		to = "designer"
	}
	if args.To != nil {
		to = ""
		if err := json.Unmarshal(args.To, &to); err != nil {
			return "", "", fmt.Errorf("destination must be a string: %w", err)
		}
	}
	if l.runRequested && (args.To == nil || to != "human") {
		return "", "", errors.New("escalate must be to human after request_run")
	}
	if to != "human" && !(to == "designer" && l.spec.ConsultEnabled && !l.spec.Consult) {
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
		escalateSchema(false),
		toolSchema("request_run", "Ask a human to approve one complete argv for execution in the blocked attempt worktree; continue, then escalate to human.", "argv reason", map[string]any{"argv": map[string]any{"type": "array", "items": field("string"), "minItems": 1, "maxItems": 32}, "reason": field("string")}),
		toolSchema("add_goal", "Register a Goal object; continue the run on success or error.", "goal", map[string]any{"goal": field("object")}),
		toolSchema("update_goal", "Update a registered Goal object; continue the run on success or error.", "goal", map[string]any{"goal": field("object")}),
	}
}

func specTools(s Spec) []codex.ToolSpec {
	role := s.Role
	if s.Consult {
		role = "maestro"
	}
	tools := toolSpecs(role, s.AcceptsChoices)
	if s.Consult {
		var selected []codex.ToolSpec
		for _, tool := range tools {
			switch tool.Name {
			case "read_file", "list_dir", "search", "update_goal", "reply", "escalate":
				selected = append(selected, tool)
			}
		}
		tools = selected
	}
	for i := range tools {
		if tools[i].Name == "escalate" {
			tools[i] = escalateSchema(s.ConsultEnabled && !s.Consult)
		}
	}
	if !s.Consult && s.Role == "maestro" && s.MaestroOnce {
		tools = append(tools, toolSchema("restart", "Request that the parent restart its child and end the run.", "", map[string]any{}))
	}
	if !s.Consult && len(s.Skills) > 0 {
		tools = append(tools, skillSchema(s.Skills))
	}
	return tools
}

func (l *loop) maestroCall(call codex.Item) (bool, string, error) {
	if l.spec.Consult {
		switch call.Name {
		case "read_file", "list_dir", "search", "update_goal", "reply", "escalate":
		default:
			return false, "tool_error: not available in consult", nil
		}
	}
	if call.Name == "request_run" {
		return false, l.requestRun(call.Arguments), nil
	}
	key, known := maestroArgument(call.Name, l.spec.MaestroOnce)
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

func (l *loop) requestRun(raw string) string {
	if l.runRequested {
		return "tool_error: one request per run"
	}
	var args struct {
		Argv   []string `json:"argv"`
		Reason string   `json:"reason"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return "tool_error: " + err.Error()
	}
	if len(args.Argv) < 1 || len(args.Argv) > 32 {
		return "tool_error: argv must contain 1–32 nonempty strings"
	}
	size := 0
	for _, arg := range args.Argv {
		if arg == "" {
			return "tool_error: argv must contain 1–32 nonempty strings"
		}
		size += len(arg)
	}
	if size > 4096 || strings.TrimSpace(args.Reason) == "" {
		return "tool_error: argv must be at most 4 KiB and reason must not be empty"
	}
	if l.spec.Actions == nil {
		return "tool_error: Maestro actions are unavailable"
	}
	if err := l.spec.Actions.RequestRun(args.Argv, args.Reason); err != nil {
		return "tool_error: " + err.Error()
	}
	l.runRequested = true
	return "ok"
}

func maestroArgument(name string, once bool) (string, bool) {
	switch name {
	case "answer", "reply":
		return "text", true
	case "close_goal", "escalate", "grant_budget", "retry":
		return "reason", true
	case "restart":
		return "", once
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
	if l.runRequested {
		switch name {
		case "escalate", "add_goal", "update_goal":
		default:
			return errors.New("escalate must be to human after request_run")
		}
	}
	switch name {
	case "reply", "escalate", "restart":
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
