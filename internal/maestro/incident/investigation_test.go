package incident

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

type investigationPeer struct {
	item                     flow.InvestigationQuery
	command                  flow.InvestigationCommand
	applications, deliveries int
	requests                 int
	lose                     bool
}

func (p *investigationPeer) QueryInvestigations(context.Context, flow.ProjectKey) ([]flow.InvestigationQuery, error) {
	if p.item.Decision != nil && (p.item.Decision.Action == "continue_work" || p.item.Decision.Action == "user_decision") {
		return nil, nil
	}
	return []flow.InvestigationQuery{p.item}, nil
}
func (p *investigationPeer) RequestInvestigation(_ context.Context, c flow.InvestigationRequest) (flow.InvestigationReceipt, error) {
	p.requests++
	return flow.InvestigationReceipt{Source: c.Source, Node: "new-analysis"}, nil
}

func TestInvestigationTerminalHistoryDoesNotRewrite(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	peer := &investigationPeer{item: flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "terminal", Incident: "terminal"}, Analysis: &flow.InvestigationReceipt{Node: "analysis"}, Run: "analysis-run", Proposal: &flow.ClaimArtifact{Binding: flow.ArtifactBinding{ID: "plan"}, Digest: sha256.Sum256([]byte("plan"))}}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	if _, err = store.db.Exec(`CREATE TRIGGER terminal_no_rewrite BEFORE UPDATE ON maestro_investigations WHEN OLD.source='terminal' BEGIN SELECT RAISE(ABORT,'terminal observation rewritten'); END`); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
			t.Fatal(err)
		}
	}
	if peer.deliveries != 1 {
		t.Fatal("terminal command polled", peer.deliveries)
	}
	peer.item = flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t2", Run: "active", Incident: "active"}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil || peer.requests != 1 {
		t.Fatal("new source blocked", err)
	}
}

func TestInvestigationWaitProjectsExistingOwner(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	peer := &investigationPeer{item: flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "source", Incident: "source"}, Analysis: &flow.InvestigationReceipt{Node: "analysis"}, Wait: &flow.InvestigationWait{Run: "analysis-run", Reason: "unsettled read receipt", Owner: "studio_effect_owner", NextAction: "confirm_exact_effect_receipt", EffectState: "unknown"}}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	items, err := store.Incidents.QueryProject(t.Context(), "p")
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	o := items[0]
	if o.State != "waiting" || o.NextOwner != "studio_effect_owner" || o.AnalysisRun != "analysis-run" || o.DecisionAction != "confirm_exact_effect_receipt" {
		t.Fatal("wait owner hidden", o)
	}
	if peer.requests != 0 || peer.deliveries != 0 {
		t.Fatal("unsafe recursive recovery", peer)
	}
}

func TestInvestigationHistoricalUserDecisionDoesNotStartAnalysis(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	peer := &investigationPeer{}
	item := flow.InvestigationQuery{
		Source:   flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "source", Incident: "source"},
		Decision: &flow.InvestigationDecision{Action: "user_decision", Reason: "historical workspace identity unavailable"},
	}
	if err = store.Incidents.reconcileInvestigation(t.Context(), peer, item); err != nil {
		t.Fatal(err)
	}
	if peer.requests != 0 || peer.deliveries != 0 {
		t.Fatal("historical prerequisite projection started recovery work", peer)
	}
	observations, err := store.Incidents.QueryProject(t.Context(), "p")
	if err != nil || len(observations) != 1 || observations[0].State != "waiting_for_user" || observations[0].NextOwner != "operator" {
		t.Fatal(observations, err)
	}
}

func (p *investigationPeer) ReplanInvestigation(context.Context, flow.ReplanInvestigationCommand) (flow.InvestigationReceipt, error) {
	return flow.InvestigationReceipt{}, errors.New("unexpected replan")
}
func (p *investigationPeer) ApplyInvestigation(_ context.Context, c flow.InvestigationCommand) (flow.InvestigationDecision, error) {
	p.deliveries++
	if p.command.CommandID != "" && p.command != c {
		return flow.InvestigationDecision{}, flow.ErrIdempotencyConflict
	}
	if p.command.CommandID == "" {
		p.command = c
		p.applications++
		p.item.Decision = &flow.InvestigationDecision{Action: "continue_work", Reason: "scoped guidance", Artifact: c.Artifact, Resumed: true}
	}
	if p.lose {
		p.lose = false
		return flow.InvestigationDecision{}, errors.New("lost response")
	}
	return *p.item.Decision, nil
}

func TestInvestigationSealedCommandReopenLostResponse(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenProcessStore(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	peer := &investigationPeer{lose: true, item: flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "source"}, Analysis: &flow.InvestigationReceipt{Node: "analysis"}, Run: "analysis-run", Proposal: &flow.ClaimArtifact{Binding: flow.ArtifactBinding{ID: "plan"}, Digest: sha256.Sum256([]byte("plan"))}}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err == nil {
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
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	if peer.applications != 1 || peer.deliveries != 2 {
		t.Fatal("duplicate mutation or terminal redelivery", peer)
	}
	var receipts int
	if err = store.db.QueryRow(`SELECT count(*) FROM maestro_investigation_commands WHERE receipt IS NOT NULL`).Scan(&receipts); err != nil || receipts != 1 {
		t.Fatal("owner receipt not recovered", receipts, err)
	}
	observations, err := store.Incidents.QueryProject(t.Context(), "p")
	if err != nil || len(observations) != 1 || observations[0].Source != "source" || observations[0].DecisionState != "applied" {
		t.Fatal(observations, err)
	}
}
