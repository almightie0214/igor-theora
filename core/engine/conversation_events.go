package engine

import (
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// restartMessage is passed as RoundMessage only when continuing an interrupted
// implement round, not when opening a new fix round.
const restartMessage = "# Restart\n프로세스가 재시작됐다. 마지막 기록 뒤의 tool 호출은 실행되지 않았을 수 있다. worktree는 그대로다. `git status`·`git diff`로 확인하고 계속하라."

// conversationFromEvents reads one run's events in store.Events (seq) order.
// The last request is the authoritative snapshot, including elided outputs.
// The restart message is deliberately not part of Prior: agent.Run appends it
// through RoundMessage when the caller continues an interrupted round.
func conversationFromEvents(events []store.Event) (*agent.Conversation, bool, error) {
	var items []codex.Item
	found, delta := false, false
	for _, event := range events {
		if !json.Valid([]byte(event.Payload)) {
			return nil, false, fmt.Errorf("parse %s event %d: invalid JSON", event.Kind, event.Seq)
		}
		if event.Kind == agent.ModelRequest {
			var request codex.Request
			if err := json.Unmarshal([]byte(event.Payload), &request); err != nil {
				return nil, false, fmt.Errorf("parse %s event %d: %w", event.Kind, event.Seq, err)
			}
			delta = request.Instructions == agent.CheckpointInstructions
		}
		if delta && (event.Kind == agent.ModelRequest || event.Kind == agent.ModelResponse) {
			continue
		}
		added, err := conversationEventItems(event)
		if err != nil {
			return nil, false, err
		}
		if event.Kind == agent.ModelRequest {
			items = added
			found = true
		} else if found {
			items = append(items, added...)
		}
	}
	if !found {
		return nil, false, nil
	}
	return &agent.Conversation{Items: answeredConversationItems(items)}, true, nil
}

// These are the values marshaled by agent's Sink, not provider wire requests.
func conversationEventItems(event store.Event) ([]codex.Item, error) {
	var items []codex.Item
	var err error
	switch event.Kind {
	case agent.ModelRequest, agent.ModelResponse:
		items, err = conversationModelItems([]byte(event.Payload))
	case agent.ToolResult:
		var output codex.Item
		err = json.Unmarshal([]byte(event.Payload), &output)
		items = []codex.Item{output}
	}
	if err != nil {
		return nil, fmt.Errorf("parse %s event %d: %w", event.Kind, event.Seq, err)
	}
	return items, nil
}

func conversationModelItems(payload []byte) ([]codex.Item, error) {
	var model struct{ Items []json.RawMessage }
	if err := json.Unmarshal(payload, &model); err != nil {
		return nil, err
	}
	items := make([]codex.Item, 0, len(model.Items))
	for _, raw := range model.Items {
		var item codex.Item
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		// Claude reasoning is marshaled as the raw signed thinking block,
		// whereas Codex reasoning carries type=reasoning.
		if item.Kind == "thinking" || item.Kind == "redacted_thinking" {
			item.Kind = "reasoning"
			item.Raw = append(json.RawMessage(nil), raw...)
		}
		items = append(items, item)
	}
	return items, nil
}

func answeredConversationItems(items []codex.Item) []codex.Item {
	calls := make(map[string]bool)
	answered := make(map[string]bool)
	for _, item := range items {
		if item.Kind == "function_call" {
			calls[item.CallID] = true
		}
		if item.Kind == "function_call_output" && calls[item.CallID] {
			answered[item.CallID] = true
		}
	}
	kept := make([]codex.Item, 0, len(items))
	for _, item := range items {
		if (item.Kind == "function_call" || item.Kind == "function_call_output") && !answered[item.CallID] {
			continue
		}
		kept = append(kept, item)
	}
	return kept
}
