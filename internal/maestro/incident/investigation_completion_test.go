package incident

import (
	"context"
	"fmt"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type exhaustedRecoveryPeer struct {
	recoveryAttempts int
	investigationPeer
	seen map[string]flow.InvestigationDecision
}

func (p *exhaustedRecoveryPeer) ApplyInvestigation(_ context.Context, c flow.InvestigationCommand) (flow.InvestigationDecision, error) {
	p.deliveries++
	if prior, ok := p.seen[c.CommandID]; ok {
		return prior, nil
	}
	if c.Disposition != flow.InvestigationCompletionRecovery {
		return flow.InvestigationDecision{}, fmt.Errorf("unexpected disposition %s", c.Disposition)
	}
	p.applications++
	action := p.applyAction
	if action == "" || c.CompletionObservationOnly {
		action = "observe"
	}
	if !c.CompletionObservationOnly {
		p.recoveryAttempts++
	}
	out := flow.InvestigationDecision{Action: action, Reason: "owner=studio; condition=settled_effect_required", Observation: c.ExpectedObservation, OwnerObservation: c.OwnerObservation}
	if p.seen == nil {
		p.seen = map[string]flow.InvestigationDecision{}
	}
	p.seen[c.CommandID] = out
	p.item.Decision = &out
	return out, nil
}
func TestExhaustedInvestigationChecksCompletionOnceAndOwnerChangeWakes(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	peer := &exhaustedRecoveryPeer{investigationPeer: investigationPeer{item: flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "source", Incident: "incident"}, Current: true, AnalysisLimitReached: true, Observation: [32]byte{1}, OwnerObservation: [32]byte{2}, ApplyObservation: [32]byte{3}}}}
	for range 3 {
		if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
			t.Fatal(err)
		}
	}
	if peer.applications != 1 || peer.requests != 0 {
		t.Fatal("exhaustion parked silently or refilled analysis", peer.applications, peer.requests)
	}
	peer.item.OwnerObservation = [32]byte{4}
	peer.item.ApplyObservation = [32]byte{5}
	for range 3 {
		if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
			t.Fatal(err)
		}
	}
	if peer.applications != 2 {
		t.Fatal("changed owner evidence did not wake once", peer.applications)
	}
}
func TestExhaustedInvestigationPreservesUserDecisionAndNoncurrentSource(t *testing.T) {
	for _, decision := range []string{"user_decision", "fresh_work", "continue_work"} {
		t.Run(decision, func(t *testing.T) {
			store, err := OpenProcessStore(t.Context(), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			peer := &exhaustedRecoveryPeer{investigationPeer: investigationPeer{preserveCurrent: true, item: flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "p", Run: "source", Incident: "incident"}, Current: true, AnalysisLimitReached: true, Decision: &flow.InvestigationDecision{Action: decision}}}}
			if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
				t.Fatal(err)
			}
			peer.item.Decision = nil
			peer.item.Current = false
			if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
				t.Fatal(err)
			}
			if peer.applications != 0 || peer.requests != 0 {
				t.Fatal("sealed decision or noncurrent source consumed", peer.applications)
			}
		})
	}
}

func TestExhaustedInvestigationEquivalentSuccessorDoesNotSpinFreshWork(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	peer := &exhaustedRecoveryPeer{investigationPeer: investigationPeer{applyAction: "fresh_work", item: flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "first", Incident: "same-incident"}, Current: true, AnalysisLimitReached: true, Observation: [32]byte{1}, OwnerObservation: [32]byte{2}, ApplyObservation: [32]byte{3}}}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	peer.item.Source.Run = "successor"
	peer.item.Decision = nil
	peer.item.ApplyObservation = [32]byte{4}
	for range 3 {
		if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
			t.Fatal(err)
		}
	}
	if peer.recoveryAttempts != 1 || peer.applications != 2 {
		t.Fatal("equivalent source restarted", peer.recoveryAttempts, peer.applications)
	}
	if peer.item.Decision == nil || peer.item.Decision.Action != "observe" {
		t.Fatal(peer.item.Decision)
	}
}
