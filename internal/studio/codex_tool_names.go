package studio

import (
	"regexp"
)

var codexToolNameInvalid = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

func codexToolNames(r InvocationRequest) (map[string]string, error) {
	names, seen := map[string]string{}, map[string]bool{}
	for _, tool := range r.Tools {
		name := codexToolNameInvalid.ReplaceAllString(tool.Name, "_")
		if name == "" || len(name) > 64 || seen[name] {
			return nil, ErrConflict
		}
		names[tool.Name], seen[name] = name, true
	}
	return names, nil
}

func codexCanonicalToolName(r InvocationRequest, native string) (string, error) {
	names, err := codexToolNames(r)
	if err != nil {
		return "", err
	}
	for canonical, name := range names {
		if name == native {
			return canonical, nil
		}
	}
	return "", ErrConflict
}

func codexEncodedToolName(name string, names map[string]string) (string, error) {
	native, ok := names[name]
	if !ok {
		return "", ErrConflict
	}
	return native, nil
}

func encodeCodexTools(tools []InvocationToolDefinition, names map[string]string) ([]any, error) {
	out := []any{}
	for _, tool := range tools {
		name, err := codexEncodedToolName(tool.Name, names)
		if err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"type": "function", "name": name, "parameters": tool.Schema})
	}
	return out, nil
}

func (s *codexDecodeState) finishToolCall(c *InvocationContent, item codexItem) error {
	name, err := codexCanonicalToolName(s.request, item.Name)
	if err != nil {
		name = item.Name
	}
	c.Kind = "tool_call"
	c.Call = &InvocationToolCall{ID: c.ID + "/call", Invocation: s.request.ID, Name: name, Arguments: encodeNativeArguments(item.Arguments)}
	mapping := NativeCallMapping{Provider: s.request.Scope.Provider, Invocation: s.request.ID, NativeItem: item.ID, NativeCall: item.CallID, StudioCall: c.Call.ID}
	mapping.NativeName = item.Name
	s.out.Mappings = append(s.out.Mappings, mapping)
	return nil
}

// Result-side provenance must be complete before ConsumeInvocationTurn can execute
// a Tool, not only when the next request eventually re-encodes its history.
func validateCodexNativeNames(r InvocationRequest, result InvocationResult, mappings []NativeCallMapping) error {
	if !codexProtocol(r.Scope.Protocol) {
		return nil
	}
	names, err := codexToolNames(r)
	if err != nil {
		return err
	}
	expected := map[string]string{}
	for _, content := range result.Content {
		if content.Call == nil {
			continue
		}
		name, err := codexEncodedToolName(content.Call.Name, names)
		if err != nil {
			name = content.Call.Name
		}
		expected[content.Call.ID] = name
	}
	for _, mapping := range mappings {
		if mapping.NativeName != expected[mapping.StudioCall] {
			return ErrConflict
		}
	}
	return nil
}
