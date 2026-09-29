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
	items                    []flow.InvestigationQuery
	command                  flow.InvestigationCommand
	applications, deliveries int
	requests                 int
	lose                     bool
	requestError             bool
	preserveCurrent          bool
	applyAction              string
}

func (p *investigationPeer) QueryInvestigations(context.Context, flow.ProjectKey) ([]flow.InvestigationQuery, error) {
	if p.items != nil {
		if !p.preserveCurrent {
			for i := range p.items {
				p.items[i].Current = true
			}
		}
		return p.items, nil
	}
	if p.item.Decision != nil && (p.item.Decision.Action == "continue_work" || p.item.Decision.Action == "user_decision") {
		return nil, nil
	}
	if !p.preserveCurrent {
		p.item.Current = true
	}
	return []flow.InvestigationQuery{p.item}, nil
}

func TestInvestigationSameIncidentAndEvidenceStartsOneAnalysis(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	evidence := [32]byte{7}
	peer := &investigationPeer{items: []flow.InvestigationQuery{
		{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "first", Incident: "incident"}, OwnerObservation: evidence},
		{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "second", Incident: "incident"}, OwnerObservation: evidence},
	}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil || peer.requests != 1 {
		t.Fatal("unchanged incident created duplicate analysis", peer.requests, err)
	}
}

func TestInvestigationDedupeSurvivesRestartAndWakesOnChange(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenProcessStore(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	peer := &investigationPeer{requestError: true, items: []flow.InvestigationQuery{
		{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "first", Incident: "incident"}, OwnerObservation: [32]byte{1}},
		{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "second", Incident: "incident"}, OwnerObservation: [32]byte{1}},
	}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err == nil || peer.requests != 1 {
		t.Fatal("failed leader request was not preserved", peer.requests, err)
	}
	store.Close()
	store, err = OpenProcessStore(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	peer.requestError = false
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil || peer.requests != 2 {
		t.Fatal("restart repeated unchanged analysis", peer.requests, err)
	}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil || peer.requests != 2 {
		t.Fatal("stable leader polled twice", peer.requests, err)
	}
	for i := range peer.items {
		peer.items[i].OwnerObservation, peer.items[i].Analysis = [32]byte{2}, nil
	}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil || peer.requests != 3 {
		t.Fatal("changed owner evidence did not wake once", peer.requests, err)
	}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil || peer.requests != 3 {
		t.Fatal(peer.requests, err)
	}
}

func TestInvestigationReplacementReusesAppliedDisposition(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	evidence := [32]byte{8}
	prior := flow.InvestigationQuery{
		Source:           flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "prior", Incident: "incident"},
		OwnerObservation: evidence,
		Decision:         &flow.InvestigationDecision{Action: "fresh_work", Reason: "owner-validated fresh", OwnerObservation: evidence, Recovery: "completion"},
	}
	if err = store.Incidents.reconcileInvestigation(t.Context(), &investigationPeer{}, prior); err != nil {
		t.Fatal(err)
	}
	peer := &investigationPeer{item: flow.InvestigationQuery{Current: true, Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "current", Incident: "incident"}, OwnerObservation: evidence, ApplyObservation: [32]byte{9}}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil || peer.requests != 0 || peer.command.Disposition != "fresh_work" {
		t.Fatal("replacement did not reuse applied disposition", peer.requests, peer.command, err)
	}
}

func TestInvestigationReplacementWaitsForInFlightLeaderThenReusesDecision(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	evidence := [32]byte{6}
	analysis := flow.InvestigationReceipt{WorkUnit: "analysis", Generation: 1}
	peer := &investigationPeer{preserveCurrent: true, items: []flow.InvestigationQuery{
		{Current: false, Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "prior", Incident: "incident"}, OwnerObservation: evidence, Analysis: &analysis},
		{Current: true, Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "current", Incident: "incident"}, OwnerObservation: evidence, ApplyObservation: [32]byte{7}},
	}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil || peer.requests != 0 || peer.deliveries != 0 {
		t.Fatal("replacement duplicated in-flight analysis", peer.requests, peer.deliveries, err)
	}
	peer.items[0].Decision = &flow.InvestigationDecision{Action: "fresh_work", Reason: "reuse fresh", OwnerObservation: evidence, Recovery: "completion"}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil || peer.requests != 0 || peer.command.Disposition != "fresh_work" {
		t.Fatal("replacement did not reuse completed disposition", peer.requests, peer.command, err)
	}
}

func TestInvestigationReplacementDoesNotReuseRejectedPlan(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	evidence := [32]byte{5}
	prior := flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "prior", Incident: "incident"}, OwnerObservation: evidence, Decision: &flow.InvestigationDecision{Action: "revise_plan", Reason: "invalid evidence"}}
	if err = store.Incidents.reconcileInvestigation(t.Context(), &investigationPeer{}, prior); err != nil {
		t.Fatal(err)
	}
	peer := &investigationPeer{item: flow.InvestigationQuery{Current: true, Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "current", Incident: "incident"}, OwnerObservation: evidence}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil || peer.requests != 1 || peer.command.Disposition != "" {
		t.Fatal("rejected plan suppressed corrected analysis", peer.requests, peer.command, err)
	}
}

func TestInvestigationNonCurrentRejectedPlanDoesNotReplan(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	peer := &investigationPeer{applyAction: "revise_plan", preserveCurrent: true, item: flow.InvestigationQuery{
		Current: false, Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "old", Incident: "incident"},
		Analysis: &flow.InvestigationReceipt{WorkUnit: "analysis"}, Run: "analysis-run",
		Proposal: &flow.ClaimArtifact{Binding: flow.ArtifactBinding{ID: "plan"}, Digest: sha256.Sum256([]byte("plan"))},
	}}
	if err = store.Incidents.ReconcileInvestigations(t.Context(), peer, "p"); err != nil || peer.deliveries != 1 {
		t.Fatal("non-current rejected plan retried impossible analysis", peer.deliveries, err)
	}
}
func (p *investigationPeer) RequestInvestigation(_ context.Context, c flow.InvestigationRequest) (flow.InvestigationReceipt, error) {
	p.requests++
	if p.requestError {
		return flow.InvestigationReceipt{}, errors.New("request lost before Flow receipt")
	}
	receipt := flow.InvestigationReceipt{Source: c.Source, WorkUnit: "new-analysis"}
	if p.item.Source.Run == c.Source {
		p.item.Analysis = &receipt
	}
	for i := range p.items {
		if p.items[i].Source.Run == c.Source {
			p.items[i].Analysis = &receipt
		}
	}
	return receipt, nil
}

func TestInvestigationTerminalHistoryDoesNotRewrite(t *testing.T) {
	store, err := OpenProcessStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	peer := &investigationPeer{item: flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "terminal", Incident: "terminal"}, Analysis: &flow.InvestigationReceipt{WorkUnit: "analysis"}, Run: "analysis-run", Proposal: &flow.ClaimArtifact{Binding: flow.ArtifactBinding{ID: "plan"}, Digest: sha256.Sum256([]byte("plan"))}}}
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
	peer := &investigationPeer{item: flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "source", Incident: "source"}, Analysis: &flow.InvestigationReceipt{WorkUnit: "analysis"}, Wait: &flow.InvestigationWait{Run: "analysis-run", Reason: "unsettled read receipt", Owner: "studio_effect_owner", NextAction: "confirm_exact_effect_receipt", EffectState: "unknown"}}}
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
		Current:  true,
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
	if c.Artifact == "" {
		p.command, p.applications = c, p.applications+1
		decision := flow.InvestigationDecision{Action: c.Disposition, OwnerObservation: c.OwnerObservation, Recovery: "completion", Resumed: c.Disposition == "continue_work"}
		if p.item.Source.Run == c.Source {
			p.item.Decision = &decision
		}
		for i := range p.items {
			if p.items[i].Source.Run == c.Source {
				p.items[i].Decision = &decision
			}
		}
		return decision, nil
	}
	if p.command.CommandID != "" && p.command != c {
		return flow.InvestigationDecision{}, flow.ErrIdempotencyConflict
	}
	if p.command.CommandID == "" {
		p.command = c
		p.applications++
		action := p.applyAction
		if action == "" {
			action = "continue_work"
		}
		p.item.Decision = &flow.InvestigationDecision{Action: action, Reason: "scoped guidance", Artifact: c.Artifact, Resumed: action == "continue_work"}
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
	peer := &investigationPeer{lose: true, item: flow.InvestigationQuery{Source: flow.InvestigationSource{Project: "p", Goal: "g", Task: "t", Run: "source"}, Analysis: &flow.InvestigationReceipt{WorkUnit: "analysis"}, Run: "analysis-run", Proposal: &flow.ClaimArtifact{Binding: flow.ArtifactBinding{ID: "plan"}, Digest: sha256.Sum256([]byte("plan"))}}}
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
