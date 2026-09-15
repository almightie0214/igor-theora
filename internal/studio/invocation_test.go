package studio

import (
	"bytes"
	"encoding/json"
	"testing"
)

func invocationFixture() InvocationRequest {
	return InvocationRequest{ID: "inv-1", Scope: InvocationScope{Provider: "codex", Principal: "local-principal", Model: "observed-model", Protocol: "fixture-v1"}, RouteRevision: "route-1", CapabilityRevision: "cap-1", Instructions: []string{"protected"}, OutputContract: "implementation_result", Content: []InvocationContent{{ID: "input-1", Kind: "text", Role: "user", Text: "read"}}, Tools: []InvocationToolDefinition{{Name: "workspace.read", Schema: json.RawMessage(`{"type":"object"}`)}}}
}
func invocationEvents() []InvocationEvent {
	return []InvocationEvent{
		{Invocation: "inv-1", ID: "e1", Sequence: 0, Kind: "start"},
		{Invocation: "inv-1", ID: "e2", Sequence: 1, Kind: "content", Content: &InvocationContent{ID: "item-1", Kind: "tool_call", Role: "assistant", Call: &InvocationToolCall{ID: "call-1", Invocation: "inv-1", Name: "workspace.read", Arguments: json.RawMessage(`{"path":"x"}`)}}},
		{Invocation: "inv-1", ID: "e3", Sequence: 2, Kind: "terminal", Terminal: &InvocationTerminal{Reason: "tool_calls", Delivery: "received", Effect: "ended", Evidence: "evidence-1"}},
	}
}
func TestInvocationCanonicalAndOrdering(t *testing.T) {
	r := invocationFixture()
	events := invocationEvents()
	result, err := AssembleInvocation(r, events)
	if err != nil {
		t.Fatal(err)
	}
	if result.Usage.Input.Value != nil || len(result.Content) != 1 {
		t.Fatal("lost unknown usage or content")
	}
	a, da, err := CanonicalInvocationRequest(r)
	if err != nil {
		t.Fatal(err)
	}
	r.Tools[0].Schema = json.RawMessage(`{ "type" : "object" }`)
	b, db, err := CanonicalInvocationRequest(r)
	if err != nil || !bytes.Equal(a, b) || da != db {
		t.Fatal("noncanonical JSON", err)
	}
	r.Tools[0].Schema = json.RawMessage(`{"type":"object","type":"string"}`)
	if _, _, err = CanonicalInvocationRequest(r); err == nil {
		t.Fatal("duplicate JSON key accepted")
	}
}
func TestInvocationEvidenceIdentity(t *testing.T) {
	r := invocationFixture()
	events := invocationEvents()
	a, da, err := CanonicalInvocationEvidence(r, events)
	if err != nil {
		t.Fatal(err)
	}
	b, db, err := CanonicalInvocationEvidence(r, events)
	if err != nil || !bytes.Equal(a, b) || da != db {
		t.Fatal("unstable evidence")
	}
	events[2].Terminal.Evidence = "different-receipt"
	_, dc, err := CanonicalInvocationEvidence(r, events)
	if err != nil || dc == da {
		t.Fatal("receipt not bound")
	}
	events[2].Terminal.Effect = "unknown"
	if _, _, err = CanonicalInvocationEvidence(r, events); err == nil {
		t.Fatal("unknown effect completed Tool turn")
	}
}

func TestInvocationRejectsUnsafeEvidence(t *testing.T) {
	tests := map[string]func([]InvocationEvent){
		"partial arguments": func(e []InvocationEvent) { e[1].Content.Call.Arguments = json.RawMessage(`{"path":`) },
		"missing call":      func(e []InvocationEvent) { e[1].Content.Call.ID = "" },
		"foreign call":      func(e []InvocationEvent) { e[1].Content.Call.Invocation = "other" },
		"duplicate event":   func(e []InvocationEvent) { e[1].ID = e[0].ID },
		"sequence":          func(e []InvocationEvent) { e[1].Sequence = 9 },
		"unknown effect":    func(e []InvocationEvent) { e[2].Terminal.Effect = "magic" },
		"missing terminal":  func(e []InvocationEvent) { e[2].Kind = "usage"; e[2].Terminal = nil; e[2].Usage = &InvocationUsage{} },
		"ambiguous payload": func(e []InvocationEvent) { e[0].Content = e[1].Content },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			e := invocationEvents()
			change(e)
			_, err := AssembleInvocation(invocationFixture(), e)
			if name == "partial arguments" {
				if err != nil {
					t.Fatal("identifiable malformed call rejected before processing", err)
				}
				return
			}
			if err == nil {
				t.Fatal("unsafe evidence accepted")
			}
		})
	}
}
