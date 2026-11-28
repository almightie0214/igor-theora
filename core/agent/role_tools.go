package agent

import (
	"context"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
)

func specTools(s Spec) []codex.ToolSpec {
	if s.Role == "retro" && s.Stage == "curate" {
		return []codex.ToolSpec{digestSchema()}
	}
	tools := toolSpecs(s.Role, s.AcceptsChoices, s.CheckTaskAnswers != nil)
	if s.Browser != nil {
		tools = append(tools, browserSchema())
	}
	if s.Web != nil {
		tools = append(tools, readURLSchema())
	}
	if s.GoalChat != nil {
		tools = append(tools, readGoalChatSchema())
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
