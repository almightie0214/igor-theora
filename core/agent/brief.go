package agent

import (
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

// BriefActions exposes only store reads and idempotent instruction delivery.
type BriefActions interface {
	Task(ref string) (string, error)
	Log(ref string, limit int) (string, error)
	Usage(goal string) (string, error)
	Tell(ref, text string) (string, error)
}

const briefToolInstructions = "Use task, log and usage for facts; tell only forwards the user's unchanged instruction to at most three Tasks. No files, commands or lifecycle actions are available. End with reply(text). Unknown facts must be identified as unknown."

func briefSchemas() []codex.ToolSpec {
	return []codex.ToolSpec{
		toolSchema("task", "Read Task fields, dependencies and runs.", "ref", map[string]any{"ref": field("string")}),
		toolSchema("log", "Read latest attempt event summaries; limit defaults to 30, maximum 100.", "ref", map[string]any{"ref": field("string"), "limit": field("integer")}),
		toolSchema("usage", "Read usage totals, optionally for one Goal.", "", map[string]any{"goal": field("string")}),
		toolSchema("tell", "Forward the user's instruction unchanged to a Task, at most three Tasks per request.", "ref text", map[string]any{"ref": field("string"), "text": field("string")}),
		toolSchema("reply", "Reply to the requesting user and end the run.", "text", map[string]any{"text": field("string")}),
	}
}

func (l *loop) briefCall(call codex.Item) (bool, string, error) {
	if call.Name == "reply" {
		text, err := parseMaestroArgument(call.Arguments, "text")
		if err != nil {
			return false, "tool_error: " + err.Error(), nil
		}
		l.result.Kind = "reply"
		l.result.Maestro = &MaestroResult{Action: "reply", Text: text}
		return true, "ok", nil
	}
	out, err := briefRead(l.spec.Brief, call)
	if err != nil {
		out = "tool_error: " + err.Error()
	}
	return false, out, nil
}

func briefRead(actions BriefActions, call codex.Item) (string, error) {
	if actions == nil {
		return "", errors.New("briefing tools unavailable")
	}
	args, err := parseToolArguments("briefer", call)
	if err != nil {
		return "", err
	}
	if call.Name != "usage" && strings.TrimSpace(args.Ref) == "" {
		return "", errors.New("ref is required")
	}
	switch call.Name {
	case "task":
		return actions.Task(args.Ref)
	case "log":
		if args.Limit == 0 {
			args.Limit = 30
		}
		if args.Limit < 1 || args.Limit > 100 {
			return "", errors.New("limit must be between 1 and 100")
		}
		return actions.Log(args.Ref, args.Limit)
	case "usage":
		return actions.Usage(args.Goal)
	case "tell":
		if strings.TrimSpace(args.Text) == "" {
			return "", errors.New("text is required")
		}
		return actions.Tell(args.Ref, args.Text)
	}
	return "", errors.New("unknown briefing tool: " + call.Name)
}
