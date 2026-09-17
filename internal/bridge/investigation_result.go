package bridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func captureInvestigation(q flow.ExecutionRequest, m flow.ClaimMaterial, c flow.SettleCommand) (flow.SettleCommand, error) {
	if len(c.Outputs) != 1 || c.Outcome != "analyzed" || c.Outputs[0].Port != "repair_proposal" {
		return c, studio.ErrConflict
	}
	raw, err := investigationProposalPayload(q, m, c.Outputs[0])
	if err != nil {
		c.Class, c.Outcome, c.Outputs = "parked", "", nil
		c.Reason, c.RemainingWork = "invalid_investigation_proposal", "Correct the investigation using the exact Source.Run, Source.ResultDigest, current ExecutionGraph and supplied input Artifact IDs. Preserve the original goal and authority."
		return c, nil
	}
	c.Outputs[0].Payload, c.Outputs[0].Digest = raw, sha256.Sum256(raw)
	return c, nil
}

func investigationProposalPayload(q flow.ExecutionRequest, m flow.ClaimMaterial, o flow.ArtifactOutput) ([]byte, error) {
	var envelope studio.LoopOutput
	if sha256.Sum256(o.Payload) != o.Digest || json.Unmarshal(o.Payload, &envelope) != nil {
		return nil, studio.ErrConflict
	}
	var p crew.RepairProposal
	d := json.NewDecoder(bytes.NewReader(envelope.Submission))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF || crew.ValidateRepairProposal(p) != nil || p.Investigation == nil || p.Summary != envelope.Summary {
		return nil, flow.ErrInvestigation
	}
	v := p.Investigation
	if !investigationSubmissionBound(q, m.Node.Investigation.Source, *v) {
		return nil, flow.ErrInvestigation
	}
	for _, id := range v.Evidence {
		found := false
		for _, input := range m.Inputs {
			found = found || input.Binding.ID == id
		}
		if !found {
			return nil, flow.ErrInvestigation
		}
	}
	return json.Marshal(p)
}

func investigationSubmissionBound(q flow.ExecutionRequest, n flow.InvestigationSource, v crew.InvestigationProposal) bool {
	return v.Source == n.Run && v.ResultDigest == n.ResultDigest && v.ExpectedRevision.ID == string(q.ExecutionGraph.ID) && v.ExpectedRevision.Revision == q.ExecutionGraph.Revision && v.ExpectedRevision.ContentDigest == q.ExecutionGraph.ContentDigest
}
