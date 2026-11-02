package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Refs and outputs must belong to this run; references cannot cross run boundaries.
func BuildRequestRefs(previous *codex.Request, refs map[string]any, outputs map[string]codex.Item, req codex.Request) (json.RawMessage, error) {
	fields, items, err := requestFields(req)
	if err != nil {
		return nil, err
	}
	keep := 0
	if previous != nil {
		old, priorItems, err := requestFields(*previous)
		if err != nil {
			return nil, err
		}
		for keep < len(items) && keep < len(priorItems) && bytes.Equal(items[keep], priorItems[keep]) {
			keep++
		}
		for _, key := range []string{"Instructions", "Tools"} {
			if bytes.Equal(fields[key], old[key]) {
				delete(fields, key)
			}
		}
	}
	var added []any
	if req.Items != nil {
		added = make([]any, 0, len(items)-keep)
	}
	for i := keep; i < len(items); i++ {
		ref, err := appendedRef(req.Items[i], items[i], refs, outputs)
		if err != nil {
			return nil, err
		}
		added = append(added, ref)
	}
	return marshalRequestRefs(fields, keep, added)
}

func requestFields(req codex.Request) (map[string]json.RawMessage, []json.RawMessage, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return nil, nil, err
	}
	var fields map[string]json.RawMessage
	var items []json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(fields["Items"], &items); err != nil {
		return nil, nil, err
	}
	delete(fields, "Items")
	return fields, items, nil
}

func appendedRef(item codex.Item, data json.RawMessage, refs map[string]any, outputs map[string]codex.Item) (any, error) {
	if ref := refs[string(data)]; ref != nil {
		return ref, nil
	}
	if output, ok := outputs[item.CallID]; ok {
		raw, err := json.Marshal(output)
		if err != nil {
			return nil, err
		}
		if bytes.Equal(raw, data) {
			return map[string]string{"tool_result": item.CallID}, nil
		}
	}
	return map[string]json.RawMessage{"item": data}, nil
}

func marshalRequestRefs(fields map[string]json.RawMessage, keep int, added []any) (json.RawMessage, error) {
	fields["Keep"], _ = json.Marshal(keep)
	var err error
	fields["Append"], err = json.Marshal(added)
	if err != nil {
		return nil, err
	}
	return json.Marshal(fields)
}

// Keep a request snapshot so conversation mutations cannot change the comparison basis.
type requestLog struct {
	events    []EventRecord // Used by refreshSpend to enforce the cache refresh cost cap.
	previous  *codex.Request
	responses int
	refs      map[string]any
	outputs   map[string]codex.Item
}

func (log *requestLog) record(kind string, data json.RawMessage) error {
	if kind != ModelRequest && kind != ModelResponse && kind != ToolResult {
		return nil
	}
	if kind == ModelResponse || kind == ToolResult {
		items, err := EventItems(EventRecord{Kind: kind, Payload: string(data)})
		if err != nil {
			return err
		}
		if kind == ModelResponse {
			if log.refs == nil {
				log.refs = make(map[string]any)
			}
			for i, item := range items {
				raw, err := json.Marshal(item)
				if err != nil {
					return err
				}
				if log.refs[string(raw)] == nil {
					log.refs[string(raw)] = map[string]int{"response": log.responses, "index": i}
				}
			}
			log.responses++
		} else {
			if log.outputs == nil {
				log.outputs = make(map[string]codex.Item)
			}
			for _, item := range items {
				log.outputs[item.CallID] = item
			}
		}
	}
	log.events = append(log.events, EventRecord{Kind: kind, Payload: string(data)})
	return nil
}

func (log *requestLog) payload(req codex.Request) (json.RawMessage, error) {
	data, err := BuildRequestRefs(log.previous, log.refs, log.outputs, req)
	if err != nil {
		return nil, err
	}
	next := req
	next.Items = slices.Clone(req.Items)
	log.previous = &next
	return data, nil
}

func (l *loop) requestPayload(req codex.Request) (json.RawMessage, error) {
	if l.spec.Sink == nil {
		return nil, nil
	}
	data, err := l.requests.payload(req)
	if err != nil {
		return nil, &RunError{Failure: "internal_error", Cause: fmt.Errorf("encode request references: %w", err)}
	}
	return data, nil
}
