package agent

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/codex"
)

// BuildRequestRefs encodes a request using only earlier items from the same run.
// A nil previous marks the first request; prior-run items must not be supplied
// in responses or outputs. Equality is on serialized items, not Go-only fields.
func BuildRequestRefs(previous *codex.Request, responses [][]codex.Item, outputs map[string]codex.Item, req codex.Request) (json.RawMessage, error) {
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
	refs, err := responseRefs(responses)
	if err != nil {
		return nil, err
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

func responseRefs(responses [][]codex.Item) (map[string]any, error) {
	refs := make(map[string]any)
	for r, items := range responses {
		for i, item := range items {
			data, err := json.Marshal(item)
			if err != nil {
				return nil, err
			}
			if refs[string(data)] == nil {
				refs[string(data)] = map[string]int{"response": r, "index": i}
			}
		}
	}
	return refs, nil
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

// requestLog contains only this run's emitted model and result events. Its
// previous request is the assembled snapshot, never the mutable conversation.
type requestLog struct {
	events    []EventRecord
	previous  *codex.Request
	responses [][]codex.Item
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
			log.responses = append(log.responses, items)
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

func (log *requestLog) payload(req codex.Request, assemble func([]EventRecord) ([]codex.Request, error)) (json.RawMessage, error) {
	data, err := BuildRequestRefs(log.previous, log.responses, log.outputs, req)
	if err != nil {
		return nil, err
	}
	actual, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	next, err := log.verify(data, actual, assemble)
	if err != nil {
		// Inline still uses the reference envelope. Include all headers so no
		// inherited value or item reference can contribute to the mismatch.
		data, err = BuildRequestRefs(nil, nil, nil, req)
		if err != nil {
			return nil, err
		}
		next, err = log.verify(data, actual, AssembleRequests)
		if err != nil {
			return nil, fmt.Errorf("inline request does not match sent request: %w", err)
		}
	}
	log.previous = &next
	return data, nil
}

func (log *requestLog) verify(data, actual []byte, assemble func([]EventRecord) ([]codex.Request, error)) (codex.Request, error) {
	events := append(append([]EventRecord(nil), log.events...), EventRecord{Kind: ModelRequest, Payload: string(data)})
	requests, err := assemble(events)
	if err != nil {
		return codex.Request{}, err
	}
	if len(requests) == 0 {
		return codex.Request{}, fmt.Errorf("assembled request missing")
	}
	next := requests[len(requests)-1]
	got, err := json.Marshal(next)
	if err != nil {
		return next, err
	}
	if !bytes.Equal(got, actual) {
		return next, fmt.Errorf("assembled request differs from sent request")
	}
	return next, nil
}

// requestPayload validates before calling the provider, including checkpoint
// requests whose events are staged until the compaction note is ready.
func (l *loop) requestPayload(req codex.Request) (json.RawMessage, error) {
	if l.spec.Sink == nil {
		return nil, nil
	}
	data, err := l.requests.payload(req, AssembleRequests)
	if err != nil {
		return nil, &RunError{Failure: "internal_error", Cause: fmt.Errorf("encode request references: %w", err)}
	}
	return data, nil
}
