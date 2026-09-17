package incident

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func repairFixture(t *testing.T) (*ConflictIncidents, *conflictPeer, RepairAssessment, crew.RepairProposal) {
	t.Helper()
	s, _, peer := incidentFixture(t)
	peer.n.IntegrationGitTargetKey = "local/main"
	peer.n.Evidence = flow.IntegrationConflictEvidence{Head: strings.Repeat("a", 40), ImplementationCommit: strings.Repeat("b", 40), MergeBases: []string{strings.Repeat("c", 40)}, Reference: flow.ConflictReference{Object: "conflict-object", Digest: sha256.Sum256([]byte("conflict"))}, Effect: "ended"}
	if err := s.Reconcile(context.Background(), peer, "p"); err != nil {
		t.Fatal(err)
	}
	p := crew.RepairProposal{Contract: crew.OutputRepairProposal, Summary: "local conflict", SourceNotification: "source", ExpectedRevision: 2, Target: peer.n.IntegrationGitTargetKey, Head: peer.n.Evidence.Head, Implementation: peer.n.Evidence.ImplementationCommit, MergeBases: peer.n.Evidence.MergeBases, EvidenceReference: "conflict-object", EffectState: "ended", Action: crew.RepairOriginalImplementer, Rationale: "preserve existing behavior"}
	a := RepairAssessment{Project: "p", Goal: "g", Task: "t", Notification: "source", Revision: peer.revision, Target: peer.n.IntegrationGitTargetKey, Head: peer.n.Evidence.Head, EffectsSettled: true, PolicyReference: "repair-policy/v1", ScopeReference: "scope/v1", AuthorityReference: "authority/v1", BudgetReference: "budget/v1", RemainingRepairs: 2, WithinScope: true, Allowed: []flow.ConflictRepairAction{flow.ConflictReprepare, flow.ConflictOriginalImplementer, flow.ConflictIsolatedFixer}, Lineage: flow.FixLineage{Project: "p", Goal: "g", Task: "t", SourceRun: "analysis-run", PreviousRun: "studio-implementation", PreviousNodeRun: "flow-implementation", FinalizationNodeRun: "finalization-run", ImplementationDigest: sha256.Sum256([]byte("implementation"))}}
	a.BudgetAvailable = true
	setRepairProposal(t, peer, p)
	return s, peer, a, p
}

func setRepairProposal(t *testing.T, peer *conflictPeer, p crew.RepairProposal) {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	peer.observation.State = flow.NodeSucceeded
	peer.observation.AcceptedRun = "analysis-run"
	peer.observation.Proposal = &flow.ClaimArtifact{Binding: flow.ArtifactBinding{ID: "proposal", Type: "repair_proposal"}, Payload: raw, Digest: sha256.Sum256(raw)}
}

func assertRepairCommand(t *testing.T, got flow.ConflictRepairCommand, a RepairAssessment) {
	t.Helper()
	if got.ExpectedRevision != a.Revision || got.ExpectedHead != a.Head || got.BudgetReference != a.BudgetReference || got.CommandID == "" || got.Digest == [32]byte{} {
		t.Fatal(got)
	}
	if got.Action != flow.ConflictReprepare && (got.Assignment == nil || string(got.Assignment.Mode) != string(got.Action) || got.Assignment.Lineage != a.Lineage) {
		t.Fatal(got)
	}
	assertRepairDigest(t, got)
}

func assertRepairDigest(t *testing.T, c flow.ConflictRepairCommand) {
	t.Helper()
	id, digest := c.CommandID, c.Digest
	c.CommandID, c.Digest = "", [32]byte{}
	raw, err := json.Marshal(c)
	if err != nil || sha256.Sum256(raw) != digest || id != c.Incident+"/repair/"+hex.EncodeToString(digest[:]) {
		t.Fatal(id, digest, err)
	}
}

func TestRepairDecisionPolicyAuthorizedWithoutApproval(t *testing.T) {
	for _, action := range []crew.RepairAction{crew.RepairReprepare, crew.RepairOriginalImplementer, crew.RepairIsolatedFixer} {
		t.Run(string(action), func(t *testing.T) {
			s, peer, a, p := repairFixture(t)
			p.Action = action
			setRepairProposal(t, peer, p)
			got, err := s.DecideRepair(context.Background(), peer, "p", "source", a)
			if err != nil || string(got.Action) != string(action) {
				t.Fatal(got, err)
			}
			assertRepairCommand(t, got, a)
			again, err := s.DecideRepair(context.Background(), peer, "p", "source", a)
			if err != nil || !reflect.DeepEqual(got, again) || peer.requests != 1 {
				t.Fatal(again, err)
			}
			item, err := s.Query(context.Background(), "p", "source")
			if err != nil || item.State != IncidentInvestigating {
				t.Fatal(item, err)
			}
		})
	}
}
