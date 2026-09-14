package bridge

import (
	"crypto/sha256"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func proposalResultFixture(t *testing.T) (crew.RepairProposal, flow.ConflictAnalysisMaterial) {
	t.Helper()
	p := crew.RepairProposal{Contract: crew.OutputRepairProposal, Summary: "conflict advice", SourceNotification: "source", ExpectedRevision: 2, Target: "target", Head: "head", Implementation: "implementation", MergeBases: []string{"base"}, EvidenceReference: "evidence", EffectState: "ended", Action: crew.RepairReprepare, Rationale: "existing scope"}
	m := flow.ConflictAnalysisMaterial{ExpectedRevision: flow.GraphRevision{ID: "graph", Revision: 2}, Source: flow.IntegrationConflictNotification{Identity: "source", Project: "p", Goal: "g", Task: "t", IntegrationGitTargetKey: "target",
		Evidence: flow.IntegrationConflictEvidence{Head: "head", ImplementationCommit: "implementation", MergeBases: []string{"base"}, Reference: flow.ConflictReference{Object: "evidence"}, Effect: "ended"}}}
	return p, m
}

func proposalArtifact(t *testing.T, p crew.RepairProposal) flow.ArtifactOutput {
	t.Helper()
	proposal, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(studio.LoopOutput{Contract: "repair_proposal", Summary: p.Summary, Submission: proposal})
	if err != nil {
		t.Fatal(err)
	}
	return flow.ArtifactOutput{Port: "repair_proposal", Type: "repair_proposal", Version: 1, Payload: raw, Digest: sha256.Sum256(raw)}
}

func TestConflictProposalResultAuthenticatesAdmittedSource(t *testing.T) {
	p, m := proposalResultFixture(t)
	raw, err := conflictProposalPayload(proposalArtifact(t, p), m)
	if err != nil {
		t.Fatal(err)
	}
	var actual crew.RepairProposal
	if json.Unmarshal(raw, &actual) != nil || !reflect.DeepEqual(actual, p) {
		t.Fatal("Role proposal was not preserved")
	}
	for _, field := range []string{"source", "revision", "target", "head", "implementation", "bases", "reference", "effect", "action"} {
		t.Run(field, func(t *testing.T) {
			p, m := proposalResultFixture(t)
			switch field {
			case "source":
				p.SourceNotification = "other"
			case "revision":
				p.ExpectedRevision++
			case "target":
				p.Target = "other"
			case "head":
				p.Head = "other"
			case "implementation":
				p.Implementation = "other"
			case "bases":
				p.MergeBases = []string{"other"}
			case "reference":
				p.EvidenceReference = "other"
			case "effect":
				p.EffectState = "unknown"
			case "action":
				p.Action = "expand_authority"
			}
			if _, err := conflictProposalPayload(proposalArtifact(t, p), m); err == nil {
				t.Fatal("forged source or unsupported action accepted")
			}
		})
	}
}

func TestConflictProposalResultRejectsEnvelopeCorruption(t *testing.T) {
	p, m := proposalResultFixture(t)
	artifact := proposalArtifact(t, p)
	artifact.Payload = append(artifact.Payload, ' ')
	if _, err := conflictProposalPayload(artifact, m); err == nil {
		t.Fatal("changed result digest accepted")
	}
}

func TestConflictAnalysisRoleRejectedBeforeExecution(t *testing.T) {
	_, material := proposalResultFixture(t)
	node, _ := json.Marshal(flow.Node{ID: "analysis", ConflictAnalysis: &material})
	m := studio.RunManifest{Admission: studio.AdmissionSnapshot{Origin: studio.ExecutionOrigin{Kind: studio.OriginNodeRun, NodeRun: &studio.NodeRunRequest{Material: &studio.TaskMaterial{Node: node}}}}}
	for _, role := range []string{"implementer", "maestro-conductor"} {
		m.Admission.Crew = []byte(`{"Role":{"ID":"` + role + `","Output":"repair_proposal"}}`)
		err := validateAnalysisRole(m)
		if (err == nil) != (role == "maestro-conductor") {
			t.Fatal("analysis Role guard", role, err)
		}
	}
}
