package incident

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestRepairDecisionSafetyMatrix(t *testing.T) {
	tests := []struct {
		name   string
		change func(*RepairAssessment, *crew.RepairProposal)
		action flow.ConflictRepairAction
		reason string
	}{
		{"head moved", func(a *RepairAssessment, _ *crew.RepairProposal) { a.Head = strings.Repeat("d", 40) }, flow.ConflictReprepare, "policy_authorized"},
		{"unknown head", func(a *RepairAssessment, _ *crew.RepairProposal) { a.Head = "" }, flow.ConflictPark, "current_head_unavailable"},
		{"unknown effects", func(a *RepairAssessment, _ *crew.RepairProposal) { a.EffectsSettled = false }, flow.ConflictPark, "effects_require_reconciliation"},
		{"budget exhausted", func(a *RepairAssessment, _ *crew.RepairProposal) { a.RemainingRepairs = 0 }, flow.ConflictPark, "repair_budget_exhausted"},
		{"missing policy", func(a *RepairAssessment, _ *crew.RepairProposal) { a.PolicyReference = "" }, flow.ConflictPark, "policy_observation_incomplete"},
		{"scope expansion", func(a *RepairAssessment, _ *crew.RepairProposal) { a.WithinScope = false }, flow.ConflictUserDecision, "scope_or_authority_approval_required"},
		{"goal change", func(a *RepairAssessment, _ *crew.RepairProposal) { a.GoalChange = true }, flow.ConflictUserDecision, "scope_or_authority_approval_required"},
		{"authority change", func(a *RepairAssessment, _ *crew.RepairProposal) { a.AuthorityChange = true }, flow.ConflictUserDecision, "scope_or_authority_approval_required"},
		{"integration policy", func(a *RepairAssessment, _ *crew.RepairProposal) { a.IntegrationPolicyChange = true }, flow.ConflictUserDecision, "scope_or_authority_approval_required"},
		{"graph redesign", func(a *RepairAssessment, _ *crew.RepairProposal) { a.GraphRedesign = true }, flow.ConflictPark, "graph_redesign_unsupported"},
		{"unapproved action", func(a *RepairAssessment, _ *crew.RepairProposal) { a.Allowed = nil }, flow.ConflictUserDecision, "repair_not_policy_authorized"},
		{"no lineage", func(a *RepairAssessment, _ *crew.RepairProposal) { a.Lineage.PreviousRun = "" }, flow.ConflictPark, "implementation_lineage_unavailable"},
		{"wrong lineage scope", func(a *RepairAssessment, _ *crew.RepairProposal) { a.Lineage.Task = "other" }, flow.ConflictPark, "implementation_lineage_unavailable"},
		{"wrong producer", func(a *RepairAssessment, _ *crew.RepairProposal) { a.Lineage.PreviousNodeRun = "analysis-run" }, flow.ConflictPark, "implementation_lineage_unavailable"},
		{"proposal park", func(_ *RepairAssessment, p *crew.RepairProposal) { p.Action = crew.RepairPark }, flow.ConflictPark, "conductor_requested_park"},
		{"proposal approval", func(_ *RepairAssessment, p *crew.RepairProposal) { p.Action = crew.RepairUserDecision }, flow.ConflictUserDecision, "conductor_requested_user_decision"},
		{"unsupported proposal", func(_ *RepairAssessment, p *crew.RepairProposal) { p.Action = "redesign" }, flow.ConflictPark, "invalid_proposal"},
		{"forged source", func(_ *RepairAssessment, p *crew.RepairProposal) { p.SourceNotification = "other" }, flow.ConflictPark, "invalid_proposal"},
		{"stale proposal", func(_ *RepairAssessment, p *crew.RepairProposal) { p.ExpectedRevision++ }, flow.ConflictPark, "invalid_proposal"},
		{"wrong proposal head", func(_ *RepairAssessment, p *crew.RepairProposal) { p.Head = strings.Repeat("d", 40) }, flow.ConflictPark, "invalid_proposal"},
		{"wrong implementation", func(_ *RepairAssessment, p *crew.RepairProposal) { p.Implementation = "other" }, flow.ConflictPark, "invalid_proposal"},
		{"wrong merge base", func(_ *RepairAssessment, p *crew.RepairProposal) { p.MergeBases = []string{"other"} }, flow.ConflictPark, "invalid_proposal"},
		{"wrong evidence", func(_ *RepairAssessment, p *crew.RepairProposal) { p.EvidenceReference = "other" }, flow.ConflictPark, "invalid_proposal"},
		{"wrong effect", func(_ *RepairAssessment, p *crew.RepairProposal) { p.EffectState = "unknown" }, flow.ConflictPark, "invalid_proposal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, peer, a, p := repairFixture(t)
			tt.change(&a, &p)
			setRepairProposal(t, peer, p)
			got, err := s.DecideRepair(context.Background(), peer, "p", "source", a)
			if err != nil || got.Action != tt.action || got.Reason != tt.reason || got.Assignment != nil {
				t.Fatal(got, err)
			}
		})
	}
}

func TestRepairDecisionObservationFences(t *testing.T) {
	tests := []struct {
		name   string
		change func(*conflictPeer, *RepairAssessment)
	}{
		{"scope", func(_ *conflictPeer, a *RepairAssessment) { a.Project = "other" }},
		{"target", func(_ *conflictPeer, a *RepairAssessment) { a.Target = "other" }},
		{"stale assessment", func(_ *conflictPeer, a *RepairAssessment) { a.Revision.Revision-- }},
		{"graph moved", func(p *conflictPeer, _ *RepairAssessment) { p.revision.Revision++ }},
		{"receipt", func(p *conflictPeer, _ *RepairAssessment) { p.observation.Receipt.Node = "other" }},
		{"running", func(p *conflictPeer, _ *RepairAssessment) { p.observation.State = flow.NodeRunning }},
		{"no accepted run", func(p *conflictPeer, _ *RepairAssessment) { p.observation.AcceptedRun = "" }},
		{"missing artifact", func(p *conflictPeer, _ *RepairAssessment) { p.observation.Proposal = nil }},
		{"corrupt digest", func(p *conflictPeer, _ *RepairAssessment) { p.observation.Proposal.Digest = [32]byte{} }},
		{"wrong artifact type", func(p *conflictPeer, _ *RepairAssessment) { p.observation.Proposal.Binding.Type = "implementation" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, peer, a, _ := repairFixture(t)
			tt.change(peer, &a)
			got, err := s.DecideRepair(context.Background(), peer, "p", "source", a)
			if err == nil || !reflect.DeepEqual(got, flow.ConflictRepairCommand{}) {
				t.Fatal(got, err)
			}
		})
	}
}

func TestRepairDecisionReopenAndDigest(t *testing.T) {
	s, peer, a, _ := repairFixture(t)
	ctx := context.Background()
	before, err := s.DecideRepair(ctx, peer, "p", "source", a)
	if err != nil {
		t.Fatal(err)
	}
	s, _ = reopenIncidentDatabase(t, s.db)
	after, err := s.DecideRepair(ctx, peer, "p", "source", a)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal(after, err)
	}
	a.AuthorityReference = "authority/v2"
	changed, err := s.DecideRepair(ctx, peer, "p", "source", a)
	if err != nil || changed.Digest == before.Digest || changed.CommandID == before.CommandID {
		t.Fatal(changed, err)
	}
	peer.revision.Revision++
	if _, err := s.DecideRepair(ctx, peer, "p", "source", a); !errors.Is(err, flow.ErrRevisionConflict) {
		t.Fatal(err)
	}
}

func TestRepairDecisionMalformedProposal(t *testing.T) {
	for _, raw := range []string{`{"proposal":"park"}`, `null`, `{} {}`, `{"action":"isolated_fixer","authority":"admin"}`} {
		t.Run(raw, func(t *testing.T) {
			s, peer, a, _ := repairFixture(t)
			peer.observation.Proposal.Payload = []byte(raw)
			peer.observation.Proposal.Digest = sha256.Sum256([]byte(raw))
			c, err := s.DecideRepair(context.Background(), peer, "p", "source", a)
			if err != nil || c.Action != flow.ConflictPark || c.Reason != "invalid_proposal" {
				t.Fatal(c, err)
			}
		})
	}
}
