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
const reviewRestartMessage = "# Restart\n프로세스가 재시작됐다. 마지막 기록 뒤의 tool 호출은 실행되지 않았을 수 있다. 같은 diff의 리뷰를 이어서 하고 `submit_review`로 끝내라."

// conversationFromEvents reads one run's events in store.Events (seq) order.
// The last request is the authoritative snapshot, including elided outputs.
// The restart message is deliberately not part of Prior: agent.Run appends it
// through RoundMessage when the caller continues an interrupted round.
func conversationFromEvents(events []store.Event) (*agent.Conversation, bool, error) {
	requests, err := RunRequests(events)
	if err != nil {
		return nil, false, err
	}
	var items []codex.Item
	var conversation agent.Conversation
	var requestItems []codex.Item
	found, delta := false, false
	requestIndex := 0
	for _, event := range events {
		if !json.Valid([]byte(event.Payload)) {
			return nil, false, fmt.Errorf("parse %s event %d: invalid JSON", event.Kind, event.Seq)
		}
		if event.Kind == agent.ModelRequest {
			delta = requests[requestIndex].Instructions == agent.CheckpointInstructions
			if !delta {
				items = requests[requestIndex].Items
				requestItems = items
				found = true
			}
			requestIndex++
			continue
		}
		if event.Kind == agent.ModelResponse {
			if delta {
				continue
			}
			var response codex.Response
			if err := json.Unmarshal([]byte(event.Payload), &response); err != nil {
				return nil, false, fmt.Errorf("parse %s event %d: %w", event.Kind, event.Seq, err)
			}
			conversation.MeasureInput(requestItems, response.Usage.Input)
			requestItems = nil
		}
		added, err := agent.EventItems(agent.EventRecord{Kind: event.Kind, Payload: event.Payload})
		if err != nil {
			return nil, false, fmt.Errorf("parse %s event %d: %w", event.Kind, event.Seq, err)
		}
		if found {
			items = append(items, added...)
		}
	}
	if !found {
		return nil, false, nil
	}
	conversation.Items = answeredConversationItems(items)
	return &conversation, true, nil
}

// RunRequests assembles one run's requests from events in sequence order.
func RunRequests(events []store.Event) ([]codex.Request, error) {
	return agent.AssembleRequests(requestRecords(events))
}

// CompactRequests verifies replacement payloads without changing stored events.
func CompactRequests(events []store.Event) ([]json.RawMessage, error) {
	return agent.CompactRequests(requestRecords(events))
}

func requestRecords(events []store.Event) []agent.EventRecord {
	records := make([]agent.EventRecord, len(events))
	for i, event := range events {
		records[i] = agent.EventRecord{Kind: event.Kind, Payload: event.Payload}
	}
	return records
}

// RunRequestEvents expands referenced requests for text display. Full snapshots
// retain their original JSON formatting; the input events are never changed.
func RunRequestEvents(events []store.Event) ([]store.Event, error) {
	records, err := agent.RequestEvents(requestRecords(events))
	if err != nil {
		return nil, err
	}
	events = append([]store.Event(nil), events...)
	for i, record := range records {
		events[i].Payload = record.Payload
	}
	return events, nil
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
