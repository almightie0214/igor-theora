package studio

import (
	"encoding/json"
	"regexp"
)

const CodexToolNamePolicy = "codex-function-names-v1"

var codexToolNameInvalid = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

func validCodexToolNamePolicy(policy string) bool {
	return policy == "" || policy == CodexToolNamePolicy
}

// Empty policy preserves historical wire bytes. New mappings are explicit
// common/Crew material and never rename canonical Tool authority.
func codexToolNames(r InvocationRequest) (map[string]string, error) {
	if r.ToolNamePolicy == "" {
		return nil, nil
	}
	if r.ToolNamePolicy != CodexToolNamePolicy {
		return nil, ErrUnavailable
	}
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
	if r.ToolNamePolicy == "" {
		return native, nil
	}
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
	if names == nil {
		return name, nil
	}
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
		return err
	}
	c.Kind = "tool_call"
	c.Call = &InvocationToolCall{ID: c.ID + "/call", Invocation: s.request.ID, Name: name, Arguments: json.RawMessage(item.Arguments)}
	mapping := NativeCallMapping{Provider: s.request.Scope.Provider, Invocation: s.request.ID, NativeItem: item.ID, NativeCall: item.CallID, StudioCall: c.Call.ID}
	if s.request.ToolNamePolicy != "" {
		mapping.NativeName = item.Name
	}
	s.out.Mappings = append(s.out.Mappings, mapping)
	return nil
}

// Result-side provenance must be complete before ConsumeNativeTurn can execute
// a Tool, not only when the next request eventually re-encodes its history.
func validateCodexNativeNames(r InvocationRequest, result InvocationResult, mappings []NativeCallMapping) error {
	if r.ToolNamePolicy == "" {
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
			return err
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
