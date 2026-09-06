package studio

import "testing"

func TestInvocationRejectsMalformedTypedStrings(t *testing.T) {
	for _, text := range []string{"\xff", "\xfe", "\ufffd"} {
		wantError := text != "\ufffd"
		requests := map[string]func(*InvocationRequest){
			"instructions":     func(r *InvocationRequest) { r.Instructions = []string{text} },
			"named capability": func(r *InvocationRequest) { r.Required = []Capability{Capability(text)} },
			"scope":            func(r *InvocationRequest) { r.Scope.Principal = text },
			"content":          func(r *InvocationRequest) { r.Content[0].Text = text },
		}
		for name, change := range requests {
			t.Run(name+text, func(t *testing.T) {
				r := invocationFixture()
				change(&r)
				if _, _, err := CanonicalInvocationRequest(r); (err != nil) != wantError {
					t.Fatalf("request error=%v", err)
				}
				if _, _, err := CanonicalInvocationEvidence(r, invocationEvents()); (err != nil) != wantError {
					t.Fatalf("evidence request error=%v", err)
				}
			})
		}
		events := map[string]func([]InvocationEvent){
			"event ID":          func(e []InvocationEvent) { e[0].ID = text },
			"terminal evidence": func(e []InvocationEvent) { e[2].Terminal.Evidence = text },
			"content text": func(e []InvocationEvent) {
				e[1].Content = &InvocationContent{ID: "text", Kind: "text", Role: "assistant", Text: text}
				e[2].Terminal.Reason = "completed"
			},
		}
		for name, change := range events {
			t.Run(name+text, func(t *testing.T) {
				e := invocationEvents()
				change(e)
				if _, _, err := CanonicalInvocationEvidence(invocationFixture(), e); (err != nil) != wantError {
					t.Fatalf("evidence error=%v", err)
				}
			})
		}
	}
}

func TestNativeMappingsRejectOtherAssembledInvocation(t *testing.T) {
	r := invocationFixture()
	other := r
	other.ID = "inv-2"
	events := invocationEvents()
	for i := range events {
		events[i].Invocation = other.ID
	}
	events[1].Content.Call.Invocation = other.ID
	result, err := AssembleInvocation(other, events)
	if err != nil {
		t.Fatal(err)
	}
	mapping := NativeCallMapping{Provider: r.Scope.Provider, Invocation: r.ID, NativeItem: "item", NativeCall: "native", StudioCall: "call-1"}
	if err = ValidateNativeCallMappings(r, result, []NativeCallMapping{mapping}); err == nil {
		t.Fatal("foreign assembled result accepted")
	}
}

func TestNativeMappingsRejectForeignOrDuplicateResult(t *testing.T) {
	r := invocationFixture()
	mapping := NativeCallMapping{Provider: r.Scope.Provider, Invocation: r.ID, NativeItem: "item", NativeCall: "native", StudioCall: "call-1"}
	tests := map[string]func(*InvocationResult){
		"foreign result": func(result *InvocationResult) { result.Invocation = "inv-2" },
		"foreign call":   func(result *InvocationResult) { result.Content[0].Call.Invocation = "inv-2" },
		"wrong version":  func(result *InvocationResult) { result.Version = "other" },
		"duplicate call": func(result *InvocationResult) { result.Content = append(result.Content, result.Content[0]) },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			result, err := AssembleInvocation(r, invocationEvents())
			if err != nil {
				t.Fatal(err)
			}
			change(&result)
			if err = ValidateNativeCallMappings(r, result, []NativeCallMapping{mapping}); err == nil {
				t.Fatal("invalid result accepted")
			}
		})
	}
}
