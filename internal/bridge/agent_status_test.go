package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestNormalizedStatusReasonPreservesIndependentEffects(t *testing.T) {
	q := flow.ExecutionRequest{Project: "p", RunID: "node-run", Epoch: 1, ClaimToken: "private"}
	m := studio.RunManifest{ID: "agent", Digest: [32]byte{1}}
	for _, reason := range []string{"context_capacity_exceeded", "context_evidence_unavailable", "preparation_unavailable", "budget_exhausted"} {
		for _, unsettled := range []bool{false, true} {
			r := studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: reason, Budget: &studio.BudgetSummary{}}
			if unsettled {
				r.Budget.Unsettled = []string{"dispatch"}
			}
			c, err := normalizeAgentResult(q, m, r, AgentBinding{}, nil)
			if err != nil || c.Reason != reason {
				t.Fatal(c, err)
			}
			if unsettled && (c.Class != "effect_unknown" || c.EffectState != "unknown") {
				t.Fatal("lost effect fence", c)
			}
			if !unsettled && c.Class == "fatal_failure" {
				t.Fatal("operational stop became semantic failure", c)
			}
		}
	}
}
