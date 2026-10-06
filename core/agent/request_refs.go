package agent

import (
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/codex"
)

// EventRecord is one event in a single run, supplied in sequence order.
type EventRecord struct {
	Kind, Payload string
}

// AssembleRequests expands request snapshots and references without changing events.
// References can only address responses and tool results already seen in this run.
func AssembleRequests(events []EventRecord) ([]codex.Request, error) {
	var requests []codex.Request
	var responses [][]codex.Item
	outputs := make(map[string]codex.Item)
	var previous codex.Request
	for i, event := range events {
		var err error
		switch event.Kind {
		case ModelRequest:
			var request codex.Request
			request, err = assembleRequest([]byte(event.Payload), previous, responses, outputs)
			if err == nil {
				requests = append(requests, request)
				previous = request
			}
		case ModelResponse:
			var items []codex.Item
			items, err = modelEventItems([]byte(event.Payload))
			responses = append(responses, items)
		case ToolResult:
			var items []codex.Item
			items, err = EventItems(event)
			for _, item := range items {
				outputs[item.CallID] = item
			}
		}
		if err != nil {
			return nil, fmt.Errorf("parse %s event %d: %w", event.Kind, i+1, err)
		}
	}
	return requests, nil
}

func assembleRequest(payload []byte, previous codex.Request, responses [][]codex.Item, outputs map[string]codex.Item) (codex.Request, error) {
	var request codex.Request
	if err := json.Unmarshal(payload, &request); err != nil {
		return request, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(payload, &fields); err != nil {
		return request, err
	}
	if raw, ok := fields["Items"]; ok {
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return request, err
		}
		var err error
		request.Items, err = requestItems(items)
		return request, err
	}
	var refs struct {
		Keep   *int
		Append []json.RawMessage
	}
	if err := json.Unmarshal(payload, &refs); err != nil {
		return request, err
	}
	if refs.Keep == nil || fields["Append"] == nil {
		return request, fmt.Errorf("request requires Items or Keep and Append")
	}
	if *refs.Keep < 0 || *refs.Keep > len(previous.Items) {
		return request, fmt.Errorf("Keep %d outside previous Items length %d", *refs.Keep, len(previous.Items))
	}
	if fields["Instructions"] == nil {
		request.Instructions = previous.Instructions
	}
	if fields["Tools"] == nil {
		request.Tools = previous.Tools
	}
	var err error
	request.Items, err = appendRequestItems(previous.Items[:*refs.Keep], refs.Append, responses, outputs)
	return request, err
}

func appendRequestItems(kept []codex.Item, refs []json.RawMessage, responses [][]codex.Item, outputs map[string]codex.Item) ([]codex.Item, error) {
	items := append([]codex.Item(nil), kept...)
	if items == nil && refs != nil {
		items = make([]codex.Item, 0, len(refs))
	}
	for i, raw := range refs {
		item, err := requestRefItem(raw, responses, outputs)
		if err != nil {
			return nil, fmt.Errorf("Append %d: %w", i, err)
		}
		items = append(items, item)
	}
	return items, nil
}

func requestRefItem(raw json.RawMessage, responses [][]codex.Item, outputs map[string]codex.Item) (codex.Item, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return codex.Item{}, err
	}
	if value, ok := fields["item"]; ok && len(fields) == 1 {
		return requestItem(value)
	}
	if value, ok := fields["tool_result"]; ok && len(fields) == 1 {
		var id string
		if err := json.Unmarshal(value, &id); err != nil {
			return codex.Item{}, err
		}
		item, found := outputs[id]
		if !found {
			return codex.Item{}, fmt.Errorf("tool_result %q not found", id)
		}
		return item, nil
	}
	if fields["response"] != nil && fields["index"] != nil && len(fields) == 2 {
		return responseRefItem(fields, responses)
	}
	return codex.Item{}, fmt.Errorf("unknown request reference: %s", raw)
}

func responseRefItem(fields map[string]json.RawMessage, responses [][]codex.Item) (codex.Item, error) {
	var response, index *int
	if err := json.Unmarshal(fields["response"], &response); err != nil {
		return codex.Item{}, err
	}
	if err := json.Unmarshal(fields["index"], &index); err != nil {
		return codex.Item{}, err
	}
	if response == nil || index == nil {
		return codex.Item{}, fmt.Errorf("response reference requires integer response and index")
	}
	if *response < 0 || *response >= len(responses) {
		return codex.Item{}, fmt.Errorf("response %d not found", *response)
	}
	if *index < 0 || *index >= len(responses[*response]) {
		return codex.Item{}, fmt.Errorf("response %d index %d not found", *response, *index)
	}
	return responses[*response][*index], nil
}

// EventItems reads response and tool-result items after a request snapshot.
func EventItems(event EventRecord) ([]codex.Item, error) {
	switch event.Kind {
	case ModelResponse:
		return modelEventItems([]byte(event.Payload))
	case ToolResult:
		var header struct{ Type string }
		if err := json.Unmarshal([]byte(event.Payload), &header); err != nil {
			return nil, err
		}
		// Non-agent runs also have tool_result events, without model items.
		if header.Type != "function_call_output" {
			return nil, nil
		}
		var item codex.Item
		err := json.Unmarshal([]byte(event.Payload), &item)
		return []codex.Item{item}, err
	default:
		return nil, nil
	}
}

func modelEventItems(payload []byte) ([]codex.Item, error) {
	var model struct{ Items []json.RawMessage }
	if err := json.Unmarshal(payload, &model); err != nil {
		return nil, err
	}
	return requestItems(model.Items)
}

func requestItems(raws []json.RawMessage) ([]codex.Item, error) {
	if raws == nil {
		return nil, nil
	}
	items := make([]codex.Item, 0, len(raws))
	for _, raw := range raws {
		item, err := requestItem(raw)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func requestItem(raw json.RawMessage) (codex.Item, error) {
	var item codex.Item
	if err := json.Unmarshal(raw, &item); err != nil {
		return item, err
	}
	if item.Kind == "thinking" || item.Kind == "redacted_thinking" {
		item.Kind = "reasoning"
		item.Raw = append(json.RawMessage(nil), raw...)
	}
	return item, nil
}
