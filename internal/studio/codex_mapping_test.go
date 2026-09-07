package studio

import (
	"encoding/json"
	"errors"
	"testing"
)

func codexMappingHistory() (InvocationRequest, []NativeCallMapping) {
	r := codecRequest()
	r.ID = "next"
	mappings := []NativeCallMapping{}
	for _, id := range []string{"a", "b"} {
		call := InvocationToolCall{ID: id, Invocation: "source", Name: "workspace.read", Arguments: json.RawMessage(`{"path":"x"}`)}
		result := InvocationToolResult{Call: id, Invocation: call.Invocation, Status: ToolSucceeded, Output: "ok", Source: "source", EffectReceipt: "receipt"}
		r.Content = append(r.Content, InvocationContent{ID: "call-" + id, Kind: "tool_call", Role: "assistant", Call: &call}, InvocationContent{ID: "result-" + id, Kind: "tool_result", Role: "tool", Result: &result})
		mappings = append(mappings, NativeCallMapping{Provider: r.Scope.Provider, Invocation: call.Invocation, StudioCall: id, NativeCall: "native-" + id, NativeItem: "item-" + id, NativeName: "workspace_read"})
	}
	return r, mappings
}

func TestCodexCodecScopedMappings(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*InvocationRequest, *[]NativeCallMapping)
		want   error
	}{
		{"valid", func(*InvocationRequest, *[]NativeCallMapping) {}, nil},
		{"native-call-collision", func(_ *InvocationRequest, m *[]NativeCallMapping) { (*m)[1].NativeCall = (*m)[0].NativeCall }, ErrConflict},
		{"native-item-collision", func(_ *InvocationRequest, m *[]NativeCallMapping) { (*m)[1].NativeItem = (*m)[0].NativeItem }, ErrConflict},
		{"cross-invocation-reuse", func(r *InvocationRequest, m *[]NativeCallMapping) {
			(*m)[1].Invocation = "other"
			(*m)[1].NativeCall, (*m)[1].NativeItem = (*m)[0].NativeCall, (*m)[0].NativeItem
			r.Content[len(r.Content)-2].Call.Invocation = "other"
			r.Content[len(r.Content)-1].Result.Invocation = "other"
		}, nil},
		{"foreign-provider", func(_ *InvocationRequest, m *[]NativeCallMapping) { (*m)[0].Provider = "codex" }, ErrConflict},
		{"foreign-source", func(_ *InvocationRequest, m *[]NativeCallMapping) { (*m)[0].Invocation = "foreign" }, ErrConflict},
		{"duplicate-studio", func(_ *InvocationRequest, m *[]NativeCallMapping) { *m = append(*m, (*m)[0]) }, ErrConflict},
		{"missing-mapping", func(_ *InvocationRequest, m *[]NativeCallMapping) { *m = (*m)[1:] }, ErrConflict},
		{"missing-native-call", func(_ *InvocationRequest, m *[]NativeCallMapping) { (*m)[0].NativeCall = "" }, ErrConflict},
		{"missing-native-item", func(_ *InvocationRequest, m *[]NativeCallMapping) { (*m)[0].NativeItem = "" }, ErrConflict},
		{"unknown-effect", func(r *InvocationRequest, _ *[]NativeCallMapping) {
			r.Content[len(r.Content)-1].Result.Status = ToolEffectUnknown
		}, ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, mappings := codexMappingHistory()
			tc.mutate(&r, &mappings)
			if _, _, err := CanonicalInvocationRequest(r); err != nil {
				t.Fatalf("invalid common history: %v", err)
			}
			wire, err := EncodeCodexInvocation(r, mappings, nil)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if tc.want != nil {
				if len(wire.Body) != 0 {
					t.Fatal("rejected request exposed wire")
				}
				return
			}
			var body struct {
				Input []struct {
					Type, ID string
					CallID   string `json:"call_id"`
				}
			}
			if err := json.Unmarshal(wire.Body, &body); err != nil {
				t.Fatal(err)
			}
			calls, results := 0, 0
			for _, item := range body.Input {
				switch item.Type {
				case "function_call":
					m := mappings[calls]
					calls++
					if item.ID != m.NativeItem || item.CallID != m.NativeCall {
						t.Fatal("call identity changed")
					}
				case "function_call_output":
					m := mappings[results]
					results++
					if item.CallID != m.NativeCall {
						t.Fatal("result identity changed")
					}
				}
			}
			if calls != 2 || results != 2 {
				t.Fatal("history lost")
			}
		})
	}
}
