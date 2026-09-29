package studio

import (
	"testing"
)

func TestFailureClassificationRequiresCurrentTerminalEvidence(t *testing.T) {
	if d := ClassifyDispatchFailure(DispatchEvidence{Status: 200}); d.Class != EffectUnknown || !d.ReconciliationRequired {
		t.Fatal("unproven effect promoted", d)
	}
	for _, e := range []DispatchEvidence{{Invocation: &InvocationDispatchEvidence{NoDispatch: true}}, {Invocation: &InvocationDispatchEvidence{Result: InvocationResult{Terminal: InvocationTerminal{Effect: "ended"}}}}} {
		if d := ClassifyDispatchFailure(e); d != (FailureDisposition{}) {
			t.Fatal(d)
		}
	}
}

func TestFailureScopeIsolation(t *testing.T) {
	previous := SelectionReceipt{CredentialRevision: "old", Binding: CallBinding{Route: SelectionRoute{Provider: "openai", Group: "shared", Account: "a", Model: "fixed"}}}
	alias := SelectionRoute{Provider: "openai", Group: "shared", Account: "b", Model: "fixed"}
	if !failureScopeMatches("group", previous, alias, "other") || !failureScopeMatches("provider", previous, alias, "other") {
		t.Fatal("alias bypass")
	}
	alias.Group = "independent"
	if failureScopeMatches("group", previous, alias, "other") {
		t.Fatal("independent group blocked")
	}
	if failureScopeMatches("credential", previous, previous.Binding.Route, "new") || !failureScopeMatches("credential", previous, previous.Binding.Route, "old") {
		t.Fatal("credential revision lost")
	}
}
