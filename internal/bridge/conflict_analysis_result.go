package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"slices"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// A misconfigured analysis binding must be rejected before any model or Tool
// executes. Result validation alone would be too late to enforce the Role.
func validateAnalysisRole(m studio.RunManifest) error {
	r := m.Admission.Origin.NodeRun
	if r == nil || r.Material == nil {
		return nil
	}
	var node flow.Node
	if json.Unmarshal(r.Material.Node, &node) != nil {
		return studio.ErrConflict
	}
	if node.Investigation == nil && node.ConflictAnalysis == nil && node.PrerequisiteAnalysis == nil {
		return nil
	}
	var snapshot crew.SnapshotMaterial
	if json.Unmarshal(m.Admission.Crew, &snapshot) != nil || snapshot.Role.ID != crew.RoleConductor || snapshot.Role.Output != crew.OutputRepairProposal {
		return studio.ErrConflict
	}
	return nil
}

func (a *agentRuntime) captureConflictAnalysis(ctx context.Context, q flow.ExecutionRequest, m studio.RunManifest, c flow.SettleCommand) (flow.SettleCommand, error) {
	if c.Class != "success" {
		return c, nil
	}
	material, err := a.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return c, err
	}
	if material.Node.ConflictAnalysis == nil {
		if material.Node.Investigation != nil {
			return captureInvestigation(q, material, c)
		}
		return capturePrerequisiteAnalysis(q, material.Node, c)
	}
	var snapshot crew.SnapshotMaterial
	if json.Unmarshal(m.Admission.Crew, &snapshot) != nil || snapshot.Role.ID != crew.RoleConductor || snapshot.Role.Output != crew.OutputRepairProposal {
		return c, studio.ErrConflict
	}
	if len(c.Outputs) != 1 || c.Outputs[0].Port != "repair_proposal" || c.Outputs[0].Type != "repair_proposal" || c.Outcome != "analyzed" {
		return c, studio.ErrConflict
	}
	raw, err := conflictProposalPayload(c.Outputs[0], *material.Node.ConflictAnalysis)
	if err != nil {
		// The loop has already proved settlement. Invalid model advice is a
		// correction boundary, not evidence of a new unknown external effect.
		c.Class, c.Outcome, c.Outputs = "parked", "", nil
		c.Reason, c.RemainingWork = "invalid_conflict_proposal", "correct conflict proposal against the admitted source evidence"
		return c, nil
	}
	c.Outputs[0].Payload, c.Outputs[0].Digest = raw, sha256.Sum256(raw)
	return c, nil
}

func conflictProposalPayload(output flow.ArtifactOutput, material flow.ConflictAnalysisMaterial) ([]byte, error) {
	var envelope studio.LoopOutput
	if sha256.Sum256(output.Payload) != output.Digest || json.Unmarshal(output.Payload, &envelope) != nil || envelope.Contract != "repair_proposal" {
		return nil, studio.ErrConflict
	}
	var proposal crew.RepairProposal
	d := json.NewDecoder(bytes.NewReader(envelope.Submission))
	d.DisallowUnknownFields()
	if d.Decode(&proposal) != nil || d.Decode(new(any)) != io.EOF || crew.ValidateRepairProposal(proposal) != nil || proposal.Summary != envelope.Summary {
		return nil, studio.ErrConflict
	}
	if !proposalMatchesSource(proposal, material) {
		return nil, studio.ErrConflict
	}
	return json.Marshal(proposal)
}

func proposalMatchesSource(p crew.RepairProposal, m flow.ConflictAnalysisMaterial) bool {
	n, e := m.Source, m.Source.Evidence
	return p.SourceNotification == n.Identity && p.ExpectedRevision == m.ExpectedRevision.Revision && p.Target == n.IntegrationGitTargetKey && p.Head == e.Head && p.Implementation == e.ImplementationCommit && slices.Equal(p.MergeBases, e.MergeBases) && p.EvidenceReference == e.Reference.Object && p.EffectState == e.Effect
}
