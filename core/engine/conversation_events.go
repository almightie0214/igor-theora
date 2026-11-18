package engine

import (
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

// The last request is the authoritative snapshot, including elided outputs.
func conversationFromEvents(events []store.Event) (*agent.Conversation, bool, error) {
	requests, err := RunRequests(events)
	if err != nil {
		return nil, false, err
	}
	var items []codex.Item
	var conversation agent.Conversation
	var request codex.Request
	found, delta := false, false
	requestIndex := 0
	for _, event := range events {
		if !json.Valid([]byte(event.Payload)) {
			return nil, false, fmt.Errorf("parse %s event %d: invalid JSON", event.Kind, event.Seq)
		}
		if event.Kind == agent.ModelRequest {
			delta = agent.CheckpointRequest(requests[requestIndex]) || requests[requestIndex].Refresh
			if !delta {
				items = requests[requestIndex].Items
				request = requests[requestIndex]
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
			if response.Refresh {
				continue
			}
			conversation.MeasureInput(request, response)
			request = codex.Request{}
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

func RunRequests(events []store.Event) ([]codex.Request, error) {
	return agent.AssembleRequests(requestRecords(events))
}

func requestRecords(events []store.Event) []agent.EventRecord {
	records := make([]agent.EventRecord, len(events))
	for i, event := range events {
		records[i] = agent.EventRecord{Kind: event.Kind, Payload: event.Payload}
	}
	return records
}

// Full snapshots keep their original JSON; the input events are never changed.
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
	calls := make(map[string]string)
	answered := make(map[string]string)
	for _, item := range items {
		if item.Kind == "function_call" {
			calls[item.CallID] = item.Name
		}
		if name, found := calls[item.CallID]; item.Kind == "function_call_output" && found {
			answered[item.CallID] = name
		}
	}
	kept := make([]codex.Item, 0, len(items))
	for _, item := range items {
		if item.Kind == "function_call" || item.Kind == "function_call_output" {
			name, found := answered[item.CallID]
			if !found {
				continue
			}
			if item.Kind == "function_call_output" {
				// The wire omits the result name; CLI replay and session matching need the live item.
				item.Name = name
			}
		}
		kept = append(kept, item)
	}
	return kept
}
