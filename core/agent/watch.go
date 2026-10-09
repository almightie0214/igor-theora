package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

const watchToolInstructions = "Read only with read_file, list_dir and search, within the worktree; never access .git or .theora. No commands, writes or read_output are available. End with ok({}) or nudge({text}), at most 2000 characters. Nudge only on observed deviation from the Task, not suspicion or size."
const directionPending = "tool_error: direction check pending; read the # Direction check message, then adjust or submit again"

type WatchResult struct {
	Action string `json:"action"`
	Text   string `json:"text,omitempty"`
}

type watchState struct {
	written bool
	used    [3]bool
}

func watchSchemas() []codex.ToolSpec {
	return []codex.ToolSpec{
		toolSchema("ok", "No evidenced direction problem; end the check.", "", map[string]any{}),
		toolSchema("nudge", "End with an evidenced direction correction (1-2000 characters).", "text", map[string]any{"text": field("string")}),
	}
}

func (l *loop) watchTerminal(call codex.Item) (bool, string, error) {
	if call.Name != "ok" && call.Name != "nudge" {
		return false, "", nil
	}
	args, err := parseToolArguments("babysitter", call)
	if err == nil && call.Name == "nudge" && (strings.TrimSpace(args.Text) == "" || utf8.RuneCountInString(args.Text) > 2000) {
		err = errors.New("text must contain 1-2000 characters")
	}
	if err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	l.result.Kind = call.Name
	l.result.Watch = &WatchResult{Action: call.Name, Text: args.Text}
	return true, "ok", nil
}

func (l *loop) checkDirection(ctx context.Context) (string, error) {
	if l.spec.Role != "implementer" || l.spec.Watch == nil {
		return "", nil
	}
	conditions := [3]bool{l.watch.written, int64(l.budgetTokens)*3 >= int64(l.spec.Limits.MaxTotalTokens), int64(l.budgetTokens)*3 >= int64(l.spec.Limits.MaxTotalTokens)*2}
	names := [3]string{"first_write", "budget_33", "budget_66"}
	var triggers []string
	for i, ready := range conditions {
		if ready && !l.watch.used[i] {
			l.watch.used[i] = true
			triggers = append(triggers, names[i])
		}
	}
	if len(triggers) == 0 {
		return "", nil
	}
	trigger := strings.Join(triggers, ",")
	trace, err := watchTrace(ctx, l.spec, l.result.Conversation.Items)
	text := ""
	if err == nil {
		text, err = l.spec.Watch(ctx, trigger, trace)
	}
	if err != nil {
		logger := l.spec.Logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Warn("direction check failed", "run", l.spec.RunID, "stage", "implement", "trigger", trigger, "error", err)
		return "", l.emit(Note, map[string]any{"watch": map[string]any{"trigger": trigger, "error": err.Error()}})
	}
	return text, l.emit(Note, map[string]any{"watch": map[string]any{"trigger": trigger, "nudged": text != ""}})
}

func watchTrace(ctx context.Context, spec Spec, items []codex.Item) (string, error) {
	changed, err := checkpointChangedFiles(ctx, spec)
	if err != nil {
		return "", fmt.Errorf("direction changes: %w", err)
	}
	diff := countedOutput{limit: 64 << 10}
	if err := readGit(ctx, spec.Worktree, &diff, "diff", "--no-ext-diff", "--no-textconv", "--end-of-options", spec.BaseCommit, "--"); err != nil {
		return "", fmt.Errorf("direction diff: %w", err)
	}
	return watchConversation(items) + "\n# Changes\n\n" + strings.Join(changed, "\n") + "\n" + diff.result(), nil
}

func watchConversation(items []codex.Item) string {
	outputs := make(map[string]string)
	for _, item := range items {
		if item.Kind == "function_call_output" {
			outputs[item.CallID] = item.Output
		}
	}
	var lines []string
	number := 0
	for _, item := range items[min(1, len(items)):] {
		text := ""
		switch item.Kind {
		case "function_call":
			number++
			out, found := outputs[item.CallID]
			if !found {
				out = "[0 bytes]"
			}
			text = fmt.Sprintf("%d. %s(%s) → %s", number, item.Name, watchHead(item.Arguments, 120), watchHead(out, 80))
		case "message":
			if item.Role == "assistant" {
				text = runeHead(item.Text, 2000)
			}
			if item.Role == "user" && (compactionInstruction(item) || checkpointMessage(item)) {
				text = item.Text
				if checkpointMessage(item) {
					text = clipOutput(text, 8<<10)
				}
			}
		}
		if text != "" {
			lines = append(lines, strings.Split(text, "\n")...)
		}
	}
	return foldWatchLines(lines)
}

func runeHead(text string, limit int) string {
	runes := []rune(text)
	return string(runes[:min(limit, len(runes))])
}

func watchHead(text string, limit int) string {
	return strings.NewReplacer("\n", " ", "\r", " ").Replace(runeHead(text, limit))
}

func foldWatchLines(lines []string) string {
	size := len(strings.Join(lines, "\n"))
	omitted := 0
	for size > 64<<10 && omitted < len(lines) {
		size -= len(lines[omitted]) + 1
		omitted++
	}
	if omitted == 0 {
		return strings.Join(lines, "\n")
	}
	for omitted < len(lines) && size+len(fmt.Sprintf("[%d earlier lines omitted]\n", omitted)) > 64<<10 {
		size -= len(lines[omitted]) + 1
		omitted++
	}
	return fmt.Sprintf("[%d earlier lines omitted]\n", omitted) + strings.Join(lines[omitted:], "\n")
}
