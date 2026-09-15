package studio

import (
	"bytes"
	"encoding/json"
)

// AssembleInvocation validates a complete common transcript without I/O. Partial
// deltas are observations only: only a matching complete content item is usable.
// Neither a ready call nor a terminal grants Tool authority or Flow acceptance.
func AssembleInvocation(r InvocationRequest, events []InvocationEvent) (InvocationResult, error) {
	result := InvocationResult{Invocation: r.ID, Content: []InvocationContent{}}
	if err := validateInvocationRequest(r); err != nil {
		return result, err
	}
	if len(events) < 2 {
		return result, ErrConflict
	}
	seen := map[string]bool{}
	state := invocationAssembly{items: map[string]bool{}, calls: map[string]bool{}, partial: map[string]string{}}
	for i, e := range events {
		if !validInvocationEventIdentity(r, e) {
			return result, ErrConflict
		}
		if seen[e.ID] || e.Sequence != uint64(i) {
			return result, ErrConflict
		}
		seen[e.ID] = true
		if err := validateInvocationEventPayload(e); err != nil {
			return result, err
		}
		if (i == 0) != (e.Kind == "start") || (i == len(events)-1) != (e.Kind == "terminal") {
			return result, ErrConflict
		}
		if err := state.apply(r, e, &result); err != nil {
			return result, err
		}
	}
	// Failed/unknown remote terminals retain partial observations, never content.
	if len(state.partial) != 0 && !invocationPartialTerminal(result.Terminal) {
		return result, ErrConflict
	}
	if result.Terminal.Reason == "tool_calls" && len(state.calls) == 0 {
		return result, ErrConflict
	}
	return result, nil
}

func invocationPartialTerminal(t InvocationTerminal) bool {
	return (t.Reason == "failed" || t.Reason == "unknown") && t.Delivery == "received" && t.Effect == "ended"
}

type invocationAssembly struct {
	items   map[string]bool
	calls   map[string]bool
	partial map[string]string
	pending string
}

func validateInvocationEventPayload(e InvocationEvent) error {
	expected := map[string][3]bool{
		"start": {}, "delta": {}, "content": {true, false, false},
		"usage": {false, true, false}, "terminal": {false, false, true},
	}
	shape, ok := expected[e.Kind]
	if !ok || shape != [3]bool{e.Content != nil, e.Usage != nil, e.Terminal != nil} {
		return ErrConflict
	}
	if e.Kind == "delta" {
		if e.Item == "" || e.Delta == "" {
			return ErrConflict
		}
		return nil
	}
	if e.Item != "" || e.Delta != "" {
		return ErrConflict
	}
	return nil
}

func validInvocationEventIdentity(r InvocationRequest, e InvocationEvent) bool {
	return e.Invocation == r.ID && e.ID != ""
}

func (s *invocationAssembly) apply(r InvocationRequest, e InvocationEvent, result *InvocationResult) error {
	switch e.Kind {
	case "delta":
		if s.items[e.Item] || (s.pending != "" && s.pending != e.Item) {
			return ErrConflict
		}
		s.pending = e.Item
		s.partial[e.Item] += e.Delta
	case "content":
		if err := s.content(r, *e.Content); err != nil {
			return err
		}
		result.Content = append(result.Content, *e.Content)
	case "usage":
		if err := validateInvocationUsage(*e.Usage); err != nil {
			return err
		}
		result.Usage = *e.Usage
	case "terminal":
		if err := validateInvocationTerminal(*e.Terminal); err != nil {
			return err
		}
		result.Terminal = *e.Terminal
	}
	return nil
}

func (s *invocationAssembly) content(r InvocationRequest, c InvocationContent) error {
	if err := validateInvocationContent(c); err != nil {
		return err
	}
	if c.Role != "assistant" || s.items[c.ID] {
		return ErrConflict
	}
	if s.pending != "" && s.pending != c.ID {
		return ErrConflict
	}
	if c.Call != nil {
		if c.Call.Invocation != r.ID || s.calls[c.Call.ID] {
			return ErrConflict
		}
		s.calls[c.Call.ID] = true
	}
	if partial, ok := s.partial[c.ID]; ok {
		if !matchesInvocationDelta(c, partial) {
			return ErrConflict
		}
		delete(s.partial, c.ID)
	}
	s.pending = ""
	s.items[c.ID] = true
	return nil
}

// JSON storage may escape argument characters without changing their values.
// Compare Tool JSON using the existing canonical contract; text stays exact.
func matchesInvocationDelta(c InvocationContent, partial string) bool {
	if c.Call == nil {
		return c.Text == partial
	}
	complete, err := canonicalJSONObject(c.Call.Arguments)
	if err != nil {
		return nativeArgumentSource(c.Call.Arguments) == partial
	}
	delta, err := canonicalJSONObject([]byte(partial))
	return err == nil && bytes.Equal(complete, delta)
}

func encodeNativeArguments(arguments string) json.RawMessage {
	raw := json.RawMessage(arguments)
	if _, err := canonicalJSONObject(raw); err == nil {
		return raw
	}
	quoted, err := json.Marshal(arguments)
	if err != nil {
		return raw
	}
	return quoted
}

func nativeArgumentSource(raw json.RawMessage) string {
	if len(raw) > 0 && raw[0] == '"' {
		var text string
		if json.Unmarshal(raw, &text) == nil {
			return text
		}
	}
	return string(raw)
}
