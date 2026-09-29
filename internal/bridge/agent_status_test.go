package bridge

import (
	"crypto/sha256"
	"errors"
	"strings"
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

func TestNormalizedAccountUnavailableUsesExistingCancellation(t *testing.T) {
	q := flow.ExecutionRequest{Project: "p", RunID: "node-run", Epoch: 1, ClaimToken: "private"}
	m := studio.RunManifest{ID: "agent", Digest: [32]byte{1}}
	for _, unsettled := range []bool{false, true} {
		budget := &studio.BudgetSummary{}
		if unsettled {
			budget.UnsettledEffects = []string{"prior-tool"}
		}
		r := studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: "account_unavailable", Budget: budget}
		c, err := normalizeAgentResult(q, m, r, AgentBinding{}, nil)
		if err != nil || c.Reason != "cancelled" || c.Outcome != "" || !strings.Contains(c.RemainingWork, "account") {
			t.Fatal(c, err)
		}
		if unsettled != (c.Class == "effect_unknown" && c.EffectState == "unknown") {
			t.Fatal("cancellation changed prior effect certainty", c)
		}
	}
}

func TestNormalizedWaitingKeepsUsageAndEffectsIndependent(t *testing.T) {
	q := flow.ExecutionRequest{Project: "p", RunID: "node-run", Epoch: 1, ClaimToken: "private"}
	m := studio.RunManifest{ID: "agent", Digest: [32]byte{1}}
	known := uint64(1)
	measure := studio.InvocationMeasure{Value: &known, Unit: "tokens", Inclusion: "total", Source: "wire"}
	knownUsage := studio.InvocationUsage{Input: measure, Output: measure, CacheRead: measure, CacheWrite: measure, Reasoning: measure}
	nullableCacheWrite := knownUsage
	nullableCacheWrite.CacheWrite.Value = nil
	for _, tc := range []struct {
		name        string
		budget      studio.BudgetSummary
		wantUnknown bool
	}{
		{name: "cost_unsettled", budget: studio.BudgetSummary{CostUnsettled: []string{"invocation"}}, wantUnknown: true},
		{name: "reasoning_unsettled", budget: studio.BudgetSummary{ReasoningUnsettled: []string{"invocation"}}, wantUnknown: true},
		{name: "nullable_cache_write", budget: studio.BudgetSummary{InvocationMeters: []studio.InvocationMeterReceipt{{Invocation: "settled", Usage: nullableCacheWrite}}}},
		{name: "known_invocation_usage", budget: studio.BudgetSummary{InvocationMeters: []studio.InvocationMeterReceipt{{Invocation: "known", Usage: knownUsage}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: "waiting", Budget: &tc.budget}
			c, err := normalizeAgentResult(q, m, r, AgentBinding{}, studio.ErrRunWaiting)
			if err != nil || c.Reason != "waiting" || c.BudgetEvidence == "" {
				t.Fatal(c, err)
			}
			if tc.name == "nullable_cache_write" && (strings.Contains(c.BudgetEvidence, `"InvocationMeters"`) || !strings.Contains(c.BudgetEvidence, "/budget")) {
				t.Fatal("result duplicated meter details or lost their owner reference", c.BudgetEvidence)
			}
			if got := c.Class == "effect_unknown" && c.EffectState == "unknown"; got != tc.wantUnknown {
				t.Fatalf("unknown=%t, want %t: %+v", got, tc.wantUnknown, c)
			}
			if !tc.wantUnknown && (c.Class != "parked" || c.EffectState != "settled") {
				t.Fatal(c)
			}
		})
	}
}

func TestRepeatedFailureInvestigationPreservesConcreteCause(t *testing.T) {
	q := flow.ExecutionRequest{Project: "p", RunID: "node-run", Epoch: 1, ClaimToken: "private"}
	m := studio.RunManifest{ID: "agent", Digest: [32]byte{1}}
	r := studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: "execution_investigation_required", Budget: &studio.BudgetSummary{}, Progress: studio.ProgressCheckpoint{Action: "investigate", Report: "Investigate repeated process.run failure: rows 0"}}
	c, err := normalizeAgentResult(q, m, r, AgentBinding{}, errors.New("repeated tool failure"))
	if err != nil || c.Reason != r.Outcome || c.RemainingWork != r.Progress.Report || c.Class != "parked" || c.EffectState != "settled" {
		t.Fatal(c, err)
	}
	r.Budget.UnsettledEffects = []string{"process"}
	c, err = normalizeAgentResult(q, m, r, AgentBinding{}, nil)
	if err != nil || c.Class != "effect_unknown" || c.EffectState != "unknown" || c.RemainingWork != r.Progress.Report {
		t.Fatal("investigation cause lost behind effect fence", c, err)
	}
}

func TestAgentCallObservationsPreserveStudioIdentity(t *testing.T) {
	digest := sha256.Sum256([]byte("operation"))
	got := agentCallObservations([]studio.CallOperationEvidence{{AgentRun: "run", Invocation: "inv", Dispatch: "dispatch", Account: "account", Route: studio.SelectionRoute{Provider: "provider", Group: "group", Account: "account", Model: "model"}, Purpose: studio.CallPurposeTokenSupervision, Outcome: "effect_unknown", Reference: "studio/intent", Digest: digest}})
	if len(got) != 1 || got[0].AgentRun != "run" || got[0].Purpose != studio.CallPurposeTokenSupervision || got[0].State != "effect_unknown" || got[0].EvidenceDigest != digest {
		t.Fatal(got)
	}
}
