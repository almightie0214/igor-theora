package agent

import (
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

func (l *loop) finishCall(call codex.Item, out string, stats batchStats) error {
	limit := 64 << 10
	if call.Name == "diff" {
		limit = 512 << 10
	}
	item := codex.Item{Kind: "function_call_output", CallID: call.CallID, Name: call.Name, Output: clipOutput(strings.ToValidUTF8(out, "\uFFFD"), limit)}
	l.result.Conversation.Items = append(l.result.Conversation.Items, item)
	var payload any = item
	switch {
	case l.checkedSubmit:
		payload = map[string]any{"type": item.Kind, "call_id": item.CallID, "name": item.Name, "output": item.Output, "submit_checked": true}
	case l.pauseCalls:
		// Item omits output names on the provider wire; events need the notice name.
		payload = map[string]string{"type": item.Kind, "call_id": item.CallID, "name": item.Name, "output": item.Output}
	case stats.run != nil:
		payload = map[string]any{"type": item.Kind, "call_id": item.CallID, "output": item.Output, "run_check": stats.run}
	case stats.items > 0:
		payload = map[string]any{"type": item.Kind, "call_id": item.CallID, "output": item.Output, "items": stats.items, "failed": stats.failed}
	case stats.look != nil:
		payload = map[string]any{"type": item.Kind, "call_id": item.CallID, "output": item.Output, "look": stats.look}
	case stats.goalChatInput > 0:
		payload = map[string]any{"type": item.Kind, "call_id": item.CallID, "output": item.Output, "goal_chat_read": map[string]int64{"input": stats.goalChatInput}}
	}
	if err := l.emit(ToolResult, payload); err != nil {
		return err
	}
	if stats.look != nil {
		l.result.Conversation.Items = append(l.result.Conversation.Items, *stats.look)
	}
	return l.ruleNotes()
}
