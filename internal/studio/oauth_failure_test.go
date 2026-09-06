package studio

import "testing"

func TestOAuthFailureIgnoresLegacyOutcome(t *testing.T) {
	for _, effect := range []string{"", "unknown"} {
		out := DispatchEvidence{Output: ChatOutput{Outcome: Completed}, OAuth: &OAuthDispatchEvidence{Result: InvocationResult{Terminal: InvocationTerminal{Effect: effect}}}}
		if d := ClassifyDispatchFailure(out); d.Class != EffectUnknown || !d.ReconciliationRequired {
			t.Fatalf("unknown OAuth promoted by Chat: %+v", d)
		}
	}
}
