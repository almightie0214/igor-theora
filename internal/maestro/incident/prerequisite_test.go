package incident

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"github.com/almightie0214/igor-theora/internal/flow"
	"reflect"
	"testing"
)

type prerequisitePeer struct {
	store                  *ConflictIncidents
	item                   flow.PrerequisiteQuery
	command                *flow.PrerequisiteCommand
	applications, releases int
	lose, corrupt          bool
}

func (p *prerequisitePeer) RedesignPrerequisite(context.Context, flow.RedesignPrerequisiteCommand) (flow.ResumeReceipt, error) {
	return flow.ResumeReceipt{}, errors.New("unexpected redesign")
}

func (p *prerequisitePeer) QueryPrerequisites(context.Context, flow.ProjectKey) ([]flow.PrerequisiteQuery, error) {
	return []flow.PrerequisiteQuery{p.item}, nil
}
func (p *prerequisitePeer) RequestPrerequisiteAnalysis(context.Context, flow.PrerequisiteRequest) (flow.PrerequisiteReceipt, error) {
	return flow.PrerequisiteReceipt{}, errors.New("unexpected redesign")
}
func (p *prerequisitePeer) ApplyPrerequisite(ctx context.Context, c flow.PrerequisiteCommand) (flow.PrerequisiteReceipt, error) {
	sealed, err := p.store.prerequisiteCommand(ctx, c.Project, c.Source)
	if err != nil || !reflect.DeepEqual(c, sealed) {
		return flow.PrerequisiteReceipt{}, errors.New("command not sealed")
	}
	if p.command != nil && !reflect.DeepEqual(*p.command, c) {
		return flow.PrerequisiteReceipt{}, flow.ErrIdempotencyConflict
	}
	if p.command == nil {
		p.command = &c
		p.applications++
		revision := c.Design.ExpectedRevision
		revision.Revision++
		p.item.Applied = &flow.PrerequisiteReceipt{Source: c.Source, Node: flow.NodeID(c.Source + "/prerequisite"), Revision: revision}
	}
	if p.lose {
		p.lose = false
		return flow.PrerequisiteReceipt{}, errors.New("response lost")
	}
	out := *p.item.Applied
	if p.corrupt {
		out.Source = "other"
	}
	return out, nil
}
func (p *prerequisitePeer) ReleasePrerequisite(_ context.Context, c flow.PrerequisiteRequest) (flow.ResumeReceipt, error) {
	p.releases++
	p.item.Released = true
	return flow.ResumeReceipt{Resumed: true, RunID: c.Source}, nil
}

func prerequisitePeerFixture(t *testing.T, s *ConflictIncidents) *prerequisitePeer {
	t.Helper()
	revision := flow.GraphRevision{ID: "graph", Revision: 2, SchemaVersion: 1, ContentDigest: sha256.Sum256([]byte("graph"))}
	d := flow.PrerequisiteDesign{Source: "B-run", ExpectedRevision: revision, After: "A", Before: "B", Reason: "needed for original goal", Work: "derive missing input", Result: "derived result", Role: "implementer", Input: "specification", Output: "implementation"}
	raw, _ := json.Marshal(map[string]any{"contract": "repair_proposal", "summary": "same-goal prerequisite", "action": "insert_prerequisite", "prerequisite": d})
	return &prerequisitePeer{store: s, item: flow.PrerequisiteQuery{Source: flow.PrerequisiteSource{Project: "p", Goal: "g", Task: "t", Run: "B-run", Node: "B", After: "A"}, Analysis: &flow.PrerequisiteReceipt{Node: "analysis", Revision: revision}, AcceptedRun: "analysis-run", AcceptedRevision: revision, Proposal: &flow.ClaimArtifact{Binding: flow.ArtifactBinding{ID: "proposal"}, Payload: raw, Digest: sha256.Sum256(raw)}}}
}

func TestPrerequisiteSealedDesignLostResponseReopen(t *testing.T) {
	ctx := context.Background()
	s, db, _ := incidentFixture(t)
	peer := prerequisitePeerFixture(t, s)
	peer.lose = true
	if err := s.ReconcilePrerequisites(ctx, peer, "p"); err == nil {
		t.Fatal("lost response hidden")
	}
	sealed, err := s.prerequisiteCommand(ctx, "p", "B-run")
	if err != nil {
		t.Fatal(err)
	}
	s, err = OpenConflictIncidents(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	peer.store = s
	// New observations are not authority to replace a completed design after an
	// uncertain apply. Even absent proposal context, replay uses the sealed command.
	peer.item.Proposal = nil
	if err = s.ReconcilePrerequisites(ctx, peer, "p"); err != nil {
		t.Fatal(err)
	}
	if peer.applications != 1 || peer.releases != 1 || !reflect.DeepEqual(sealed, *peer.command) {
		t.Fatal("duplicate design or application", peer)
	}
	if err = s.ReconcilePrerequisites(ctx, peer, "p"); err != nil || peer.releases != 1 {
		t.Fatal("released work replayed", err)
	}
}

func TestPrerequisiteDesignPersistenceAndReceiptFences(t *testing.T) {
	ctx := context.Background()
	s, db, _ := incidentFixture(t)
	peer := prerequisitePeerFixture(t, s)
	if _, err := db.Exec(`CREATE TRIGGER reject_design BEFORE INSERT ON maestro_prerequisite_designs BEGIN SELECT RAISE(ABORT,'design storage interrupted'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.ReconcilePrerequisites(ctx, peer, "p"); err == nil || peer.applications != 0 {
		t.Fatal("unsealed design delivered", err)
	}
	if _, err := db.Exec(`DROP TRIGGER reject_design`); err != nil {
		t.Fatal(err)
	}
	peer.corrupt = true
	if err := s.ReconcilePrerequisites(ctx, peer, "p"); err == nil || peer.releases != 0 {
		t.Fatal("foreign receipt released B", err)
	}
	peer.corrupt = false
	if err := s.ReconcilePrerequisites(ctx, peer, "p"); err != nil || peer.applications != 1 || peer.releases != 1 {
		t.Fatal("recovery", err)
	}
}

func TestPrerequisiteDesignUsesAcceptedAdmissionNotRegistration(t *testing.T) {
	s, _, _ := incidentFixture(t)
	p := prerequisitePeerFixture(t, s)
	registration := p.item.Analysis.Revision
	p.item.AcceptedRevision.Revision++
	p.item.AcceptedRevision.ContentDigest = sha256.Sum256([]byte("new admission"))
	var proposal map[string]json.RawMessage
	if err := json.Unmarshal(p.item.Proposal.Payload, &proposal); err != nil {
		t.Fatal(err)
	}
	var design flow.PrerequisiteDesign
	if err := json.Unmarshal(proposal["prerequisite"], &design); err != nil {
		t.Fatal(err)
	}
	design.ExpectedRevision = p.item.AcceptedRevision
	proposal["prerequisite"], _ = json.Marshal(design)
	p.item.Proposal.Payload, _ = json.Marshal(proposal)
	p.item.Proposal.Digest = sha256.Sum256(p.item.Proposal.Payload)
	if err := s.ReconcilePrerequisites(context.Background(), p, "p"); err != nil {
		t.Fatal(err)
	}
	if p.command.Design.ExpectedRevision != p.item.AcceptedRevision || p.item.Analysis.Revision != registration {
		t.Fatal("admission binding or registration history lost")
	}
}
