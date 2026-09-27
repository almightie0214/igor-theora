package incident

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type completionPeer struct {
	items      []flow.TaskCompletionRecoveryItem
	outcomes   map[string]flow.TaskCompletionRecoveryDelivery
	deliveries map[string]int
	lose       bool
}

func (p *completionPeer) QueryTaskCompletionRecovery(context.Context, flow.ProjectKey) ([]flow.TaskCompletionRecoveryItem, error) {
	return p.items, nil
}

func (p *completionPeer) RecoverTaskCompletion(_ context.Context, c flow.TaskCompletionRecoveryCommand) (flow.TaskCompletionRecoveryDelivery, error) {
	p.deliveries[c.CommandID]++
	if p.lose {
		p.lose, p.items = false, nil
		return flow.TaskCompletionRecoveryDelivery{}, errors.New("lost committed response")
	}
	if out, ok := p.outcomes[c.CommandID]; ok {
		return out, nil
	}
	return flow.TaskCompletionRecoveryDelivery{Receipt: &flow.TaskCompletionRecoveryReceipt{Reference: c.PathReference, SourceRun: c.SourceRun}}, nil
}

func completionItem(id string) flow.TaskCompletionRecoveryItem {
	return flow.TaskCompletionRecoveryItem{
		Observation: flow.TaskCompletionObservation{Path: flow.TaskCompletionPath{Ref: flow.ScopeTaskRef{Goal: "g", Task: flow.TaskID(id)}}},
		Command:     &flow.TaskCompletionRecoveryCommand{Project: "p", Goal: "g", Task: flow.TaskID(id), CommandID: id, PathReference: "path/" + id, SourceRun: "source/" + id},
	}
}

func TestTaskCompletionSealedCommandReopenLostResponse(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenProcessStore(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	peer := &completionPeer{items: []flow.TaskCompletionRecoveryItem{completionItem("a")}, deliveries: map[string]int{}, lose: true}
	if err = store.Incidents.ReconcileTaskCompletion(t.Context(), peer, "p"); err == nil {
		t.Fatal("lost response hidden")
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = OpenProcessStore(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for range 3 {
		if err = store.Incidents.ReconcileTaskCompletion(t.Context(), peer, "p"); err != nil {
			t.Fatal(err)
		}
	}
	if peer.deliveries["a"] != 2 {
		t.Fatal("missing replay or duplicate completed delivery", peer.deliveries)
	}
	var completed int
	if err = store.db.QueryRow(`SELECT completed FROM maestro_task_completion_commands WHERE command_id='a'`).Scan(&completed); err != nil || completed != 1 {
		t.Fatal(completed, err)
	}
}

func TestTaskCompletionOwnerWaitAndObsoleteDoNotBlockIndependentWork(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	wait := flow.TaskCompletionRecoveryDelivery{Owner: "studio", Reason: "unknown effect", WakeCondition: "exact receipt reconciled"}
	peer := &completionPeer{items: []flow.TaskCompletionRecoveryItem{completionItem("a"), completionItem("b")}, deliveries: map[string]int{}, outcomes: map[string]flow.TaskCompletionRecoveryDelivery{"a": wait}}
	if err = store.Incidents.ReconcileTaskCompletion(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	if peer.deliveries["b"] != 1 {
		t.Fatal("independent Task blocked", peer.deliveries)
	}
	if _, err = store.db.Exec(`CREATE TRIGGER completion_no_rewrite BEFORE UPDATE ON maestro_task_completion BEGIN SELECT RAISE(ABORT,'unchanged observation rewritten'); END`); err != nil {
		t.Fatal(err)
	}
	if err = store.Incidents.ReconcileTaskCompletion(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	peer.outcomes["a"] = flow.TaskCompletionRecoveryDelivery{Owner: "flow", Reason: "held source superseded", WakeCondition: "current intent", Obsolete: true}
	if err = store.Incidents.ReconcileTaskCompletion(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	peer.items = nil
	if err = store.Incidents.ReconcileTaskCompletion(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	if peer.deliveries["a"] != 3 || peer.deliveries["b"] != 1 {
		t.Fatal("completed commands delivered again", peer.deliveries)
	}
	if _, err = store.db.Exec(`DROP TRIGGER completion_no_rewrite`); err != nil {
		t.Fatal(err)
	}
	next := completionItem("a")
	next.Command.CommandID = "a/new-owner-evidence"
	peer.items = []flow.TaskCompletionRecoveryItem{next}
	if err = store.Incidents.ReconcileTaskCompletion(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	if peer.deliveries[next.Command.CommandID] != 1 {
		t.Fatal("obsolete command poisoned new observation", peer.deliveries)
	}
}

func TestTaskCompletionAnalysisCapDoesNotRequestMoreDiagnostics(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	peer := &investigationPeer{item: flow.InvestigationQuery{AnalysisLimitReached: true, Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "source"}}}
	for range 2 {
		if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
			t.Fatal(err)
		}
	}
	peer.item.Analysis = &flow.InvestigationReceipt{Node: "analysis"}
	peer.item.Run = "analysis-run"
	peer.item.Decision = &flow.InvestigationDecision{Action: "revise_plan"}
	peer.item.Proposal = &flow.ClaimArtifact{Binding: flow.ArtifactBinding{ID: "proposal"}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	if peer.requests != 0 || peer.deliveries != 0 {
		t.Fatal("analysis allowance reset", peer)
	}
}
