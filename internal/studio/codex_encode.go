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
	SourceInvocation string  `json:",omitempty"`
	OutputIndex      *uint64 `json:",omitempty"`
	ExactBody        []byte  `json:",omitempty"`
}

// EncodeCodexInvocation is pure encoding, not route or budget authorization.
func EncodeCodexInvocation(r InvocationRequest, mappings []NativeCallMapping, private []CodexPrivateMaterial) (EncodedInvocation, error) {
	var out EncodedInvocation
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
	input, err := encodeProtectedCodexInput(r, historyMappings, names, private)
	if err != nil {
		return out, err
	}
	tools, err := encodeCodexTools(r.Tools, names)
	if err != nil {
		return out, err
	}
	fields := map[string]any{"model": r.Scope.Model, "instructions": strings.Join(r.Instructions, "\n"), "tools": tools, "stream": true, "store": false, "include": []string{"reasoning.encrypted_content"}}
	fields["reasoning"] = map[string]string{"effort": r.Effort}
	fields["parallel_tool_calls"] = false
	if r.Session != "" {
		fields["prompt_cache_key"] = r.Session
	}
	if r.Tier != "" {
		fields["service_tier"] = r.Tier
	}
	fields["input"] = input
	body, err := marshalCodexEnvelope(fields)
	if err != nil {
		return out, err
	}
	out = EncodedInvocation{Body: body, CommonDigest: digest, WireDigest: sha256.Sum256(body)}
	if len(body) > MaxCodexWireBytes {
		return out, ErrContextCapacity
	}
	return out, nil
}

// Encoding rejection data is not dispatch permission. Only the actual pure
// encoder's oversized result may proceed to Store-owned no-send admission.
func codexEncodedSizeRejection(r InvocationRequest, wire EncodedInvocation, err error) bool {
	return r.Scope.Protocol == CodexProtocol && err == ErrContextCapacity && len(wire.Body) > MaxCodexWireBytes
}

func encodeCodexContent(c InvocationContent, mappings map[string]NativeCallMapping, names map[string]string) (any, error) {
	if c.Kind == "text" || c.Kind == InvocationContentRetrieval {
		if c.Role == "tool" {
			return nil, ErrUnavailable
		}
		kind := "input_text"
		if c.Role == "assistant" {
			kind = "output_text"
		}
		message := map[string]any{"type": "message", "role": c.Role, "content": []any{map[string]any{"type": kind, "text": c.Text}}}
		if c.Phase != "" {
			message["phase"] = c.Phase
		}
		return message, nil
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
		if err != nil {
			name = found.NativeName
		} else if found.NativeName != name {
			return nil, ErrConflict
		}
		if name == "" || found.NativeCall == "" || found.NativeItem == "" {
			return nil, ErrConflict
		}
		return map[string]any{"type": "function_call", "id": found.NativeItem, "call_id": found.NativeCall, "name": name, "arguments": nativeArgumentSource(c.Call.Arguments)}, nil
	}
	if c.Result.Status == ToolEffectUnknown && c.Result.Consumption == "" {
		return nil, ErrUnavailable
	}
	output, _ := json.Marshal(c.Result)
	return map[string]any{"type": "function_call_output", "call_id": found.NativeCall, "output": string(output)}, nil
}
