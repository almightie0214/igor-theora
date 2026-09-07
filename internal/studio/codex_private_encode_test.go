package studio

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func exactPrivateFixture() (InvocationRequest, []NativeCallMapping, []CodexPrivateMaterial) {
	r, _ := capacityFixture()
	r.ContextPolicy, r.LocalReserveTokens = CodexLocalReserveContextPolicy, 16000
	r.PrivateContinuationPolicy, r.ToolNamePolicy = CodexProtectedPrivatePolicy, CodexToolNamePolicy
	source := "source-invocation"
	call := InvocationToolCall{ID: "source-call", Invocation: source, Name: "workspace.read", Arguments: json.RawMessage(`{"path":"x"}`)}
	result := InvocationToolResult{Call: call.ID, Invocation: source, Status: ToolSucceeded, Output: "read result", Source: call.ID, EffectReceipt: "receipt"}
	r.Content = append(r.Content, InvocationContent{ID: source + "/item/1", Kind: "tool_call", Role: "assistant", Call: &call}, InvocationContent{ID: source + "/item/3", Kind: "text", Role: "assistant", Text: "after private"}, InvocationContent{ID: call.ID + "-result", Kind: "tool_result", Role: "tool", Result: &result})
	zero, two := uint64(0), uint64(2)
	private := []CodexPrivateMaterial{
		{Ref: InvocationPrivateRef{Scope: r.Scope, Reference: source + "/item/0/private"}, SourceInvocation: source, OutputIndex: &zero, ExactBody: []byte(`{ "type":"reasoning", "id":"rs0", "summary":[{"type":"summary_text","text":"<private>"}], "encrypted_content":"cipher0" }`)},
		{Ref: InvocationPrivateRef{Scope: r.Scope, Reference: source + "/item/2/private"}, SourceInvocation: source, OutputIndex: &two, ExactBody: []byte(`{"type":"reasoning","id":"rs2","summary":[],"encrypted_content":"cipher2"}`)},
	}
	for _, p := range private {
		r.Private = append(r.Private, p.Ref)
	}
	return r, []NativeCallMapping{{Provider: r.Scope.Provider, Invocation: source, StudioCall: call.ID, NativeCall: "native-call", NativeItem: "native-item", NativeName: "workspace_read"}}, private
}

func TestCodexPrivateExactBytesAndOriginalOrder(t *testing.T) {
	r, m, p := exactPrivateFixture()
	stored, _ := json.Marshal(p)
	var restored []CodexPrivateMaterial
	if err := json.Unmarshal(stored, &restored); err != nil {
		t.Fatal(err)
	}
	w, err := EncodeCodexInvocation(r, m, restored)
	if err != nil {
		t.Fatal(err)
	}
	var body struct{ Input []json.RawMessage }
	if err = json.Unmarshal(w.Body, &body); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(body.Input[1], p[0].ExactBody) || !bytes.Equal(body.Input[3], p[1].ExactBody) {
		t.Fatal("private bytes/order normalized")
	}
	if !bytes.Contains(w.Body, p[0].ExactBody) || !bytes.Contains(w.Body, []byte("workspace_read")) {
		t.Fatal("private/native encoding")
	}
	_, model := capacityFixture()
	model.Context.EffectiveInputPercent = nil
	o, err := measureCodexCapacity(r, w, model)
	if err != nil || o.PrivateContext != "unknown" || o.EstimateScope != "encoded_envelope_only" || o.EstimatedInputTokens == 0 {
		t.Fatal("opaque contribution misrepresented", o, err)
	}
}

func TestCodexPrivateEncodingRejectsForeignOrderAndSize(t *testing.T) {
	for _, mode := range []string{"scope", "ref", "order", "position", "source", "legacy-body", "oversize", "default-policy", "hard-output", "money"} {
		t.Run(mode, func(t *testing.T) {
			r, m, p := exactPrivateFixture()
			switch mode {
			case "scope":
				p[0].Ref.Scope.Principal = "foreign"
			case "ref":
				p[0].Ref.Reference = "foreign"
			case "order":
				p[0], p[1] = p[1], p[0]
				r.Private[0], r.Private[1] = r.Private[1], r.Private[0]
			case "position":
				p[0].OutputIndex = nil
			case "source":
				p[0].SourceInvocation = "foreign"
			case "legacy-body":
				p[0].Body = p[0].ExactBody
			case "oversize":
				p[0].ExactBody = []byte(strings.Repeat(" ", MaxCodexFrameBytes+1))
			case "default-policy":
				r.PrivateContinuationPolicy = ""
			case "hard-output":
				n := uint64(1)
				r.Budget.MaxOutputTokens = &n
			case "money":
				n := uint64(1)
				r.Budget.MonetaryCap = &n
			}
			if _, err := EncodeCodexInvocation(r, m, p); err == nil {
				t.Fatal("invalid private input accepted")
			}
		})
	}
}
