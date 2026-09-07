package studio

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
)

const MaxCodexWireBytes = 4 << 20

// CodexPrivateMaterial is detached adapter-only material, never public content.
// Persistence owns protection and resolving references within the exact scope.
type CodexPrivateMaterial struct {
	Ref              InvocationPrivateRef
	Body             json.RawMessage `json:",omitempty"`
	SourceInvocation string          `json:",omitempty"`
	OutputIndex      *uint64         `json:",omitempty"`
	ExactBody        []byte          `json:",omitempty"`
}
type CodexEncodedInvocation struct {
	Body                     []byte
	CommonDigest, WireDigest [32]byte
}

// EncodeCodexInvocation is pure encoding, not route or budget authorization.
func EncodeCodexInvocation(r InvocationRequest, mappings []NativeCallMapping, private []CodexPrivateMaterial) (CodexEncodedInvocation, error) {
	var out CodexEncodedInvocation
	_, digest, err := CanonicalInvocationRequest(r)
	if err != nil {
		return out, err
	}
	if r.Scope.Provider != "openai" || !codexProtocol(r.Scope.Protocol) {
		return out, ErrUnavailable
	}
	if err := codexRequestOptions(r); err != nil {
		return out, err
	}
	historyMappings, err := codexHistoryMappings(r, mappings)
	if err != nil {
		return out, err
	}
	names, err := codexToolNames(r)
	if err != nil {
		return out, err
	}
	input, err := encodeCodexInput(r, historyMappings, names, private)
	if err != nil {
		return out, err
	}
	tools, err := encodeCodexTools(r.Tools, names)
	if err != nil {
		return out, err
	}
	fields := map[string]any{"model": r.Scope.Model, "instructions": strings.Join(r.Instructions, "\n"), "input": input, "tools": tools, "stream": true, "store": false, "include": []string{"reasoning.encrypted_content"}}
	if r.Scope.Protocol == CodexProductionRevision {
		fields["reasoning"] = map[string]string{"effort": r.Effort}
		fields["parallel_tool_calls"] = false
		if r.Tier != "" {
			fields["service_tier"] = r.Tier
		}
	}
	body, err := marshalCodexEnvelope(fields)
	if err != nil {
		return out, err
	}
	out = CodexEncodedInvocation{body, digest, sha256.Sum256(body)}
	if len(body) > MaxCodexWireBytes {
		return out, ErrContextCapacity
	}
	return out, nil
}

// Encoding rejection data is not dispatch permission. Only the actual pure
// encoder's oversized V2 result may proceed to Store-owned no-send admission.
func codexEncodedSizeRejection(r InvocationRequest, wire CodexEncodedInvocation, err error) bool {
	return r.Scope.Protocol == CodexProductionRevision && err == ErrContextCapacity && len(wire.Body) > MaxCodexWireBytes
}

func encodeCodexPrivate(r InvocationRequest, private []CodexPrivateMaterial) ([]any, error) {
	if len(private) != len(r.Private) {
		return nil, ErrConflict
	}
	input := []any{}
	for i, p := range private {
		if p.Ref != r.Private[i] || p.Ref.Scope != r.Scope {
			return nil, ErrConflict
		}
		if err := validateCodexPrivateFields(p.Body); err != nil {
			return nil, err
		}
		var item codexItem
		if err := decodeCodexJSON(p.Body, &item); err != nil {
			return nil, err
		}
		if item.Type != "reasoning" || item.ID == "" || item.Encrypted == "" {
			return nil, ErrConflict
		}
		input = append(input, json.RawMessage(p.Body))
	}
	return input, nil
}
func validateCodexPrivateFields(body []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return ErrConflict
	}
	for key := range fields {
		if key == "summary" && string(fields[key]) == "[]" {
			continue
		}
		if key != "type" && key != "id" && key != "encrypted_content" {
			return ErrConflict
		}
	}
	return nil
}

func encodeCodexContent(c InvocationContent, mappings map[string]NativeCallMapping, names map[string]string) (any, error) {
	if c.Kind == "text" {
		if c.Role == "tool" {
			return nil, ErrUnavailable
		}
		kind := "input_text"
		if c.Role == "assistant" {
			kind = "output_text"
		}
		return map[string]any{"type": "message", "role": c.Role, "content": []any{map[string]any{"type": kind, "text": c.Text}}}, nil
	}
	call := ""
	if c.Call != nil {
		call = c.Call.ID
	} else {
		call = c.Result.Call
	}
	found := mappings[call]
	if c.Call != nil {
		name, err := codexEncodedToolName(c.Call.Name, names)
		if err != nil || (names != nil && found.NativeName != name) {
			return nil, ErrConflict
		}
		return map[string]any{"type": "function_call", "id": found.NativeItem, "call_id": found.NativeCall, "name": name, "arguments": string(c.Call.Arguments)}, nil
	}
	if c.Result.Status == ToolEffectUnknown {
		return nil, ErrUnavailable
	}
	output, _ := json.Marshal(c.Result)
	return map[string]any{"type": "function_call_output", "call_id": found.NativeCall, "output": string(output)}, nil
}
