package agent

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/core/codex"
)

// DesignActions saves a draft through the engine's Goal validation path.
type DesignActions interface {
	SaveDraft(design string, goal json.RawMessage) (string, error)
}

const designerToolInstructions = "Use the provided JSON tools. Paths are relative to your worktree; never access .git or .theora. Only read_file, list_dir and search read files; there are no writing, run or read_output tools. Save changed drafts with save_draft(design, goal) before reply(text). goal must be an object without a design key; registration belongs to the user. save_draft continues the run on success or tool error. End with exactly one reply."

func designerSchemas() []codex.ToolSpec {
	return []codex.ToolSpec{
		toolSchema("save_draft", "Save a design and Goal object as a validated draft, not a registered Goal; continue the run on success or error. The Goal object must not contain design.", "design goal", map[string]any{"design": field("string"), "goal": field("object")}),
		toolSchema("reply", "Reply to the requesting user and end the run.", "text", map[string]any{"text": field("string")}),
	}
}

func (l *loop) designerCall(call codex.Item) (bool, string, error) {
	switch call.Name {
	case "reply":
		text, err := parseMaestroArgument(call.Arguments, "text")
		if err != nil {
			return false, "tool_error: " + err.Error(), nil
		}
		l.result.Kind = "reply"
		l.result.Maestro = &MaestroResult{Action: "reply", Text: text}
		return true, "ok", nil
	case "save_draft":
		design, goal, err := parseDraftArguments(call.Arguments)
		if err != nil {
			return false, "tool_error: " + err.Error(), nil
		}
		if l.spec.Design == nil {
			return false, "tool_error: design actions unavailable", nil
		}
		out, err := l.spec.Design.SaveDraft(design, goal)
		if err != nil {
			out = "tool_error: " + err.Error()
		}
		return false, out, nil
	default:
		return false, "", nil
	}
}

func parseDraftArguments(raw string) (string, json.RawMessage, error) {
	var args struct {
		Design *string         `json:"design"`
		Goal   json.RawMessage `json:"goal"`
	}
	if err := decodeArguments(raw, &args); err != nil {
		return "", nil, err
	}
	if args.Design == nil {
		return "", nil, errors.New("design must be a string")
	}
	var goal map[string]json.RawMessage
	if err := json.Unmarshal(args.Goal, &goal); err != nil {
		return "", nil, fmt.Errorf("goal must be a JSON object: %w", err)
	}
	if goal == nil {
		return "", nil, errors.New("goal must be a JSON object")
	}
	return *args.Design, args.Goal, nil
}
