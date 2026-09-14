package bridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"io"
)

func capturePrerequisiteAnalysis(q flow.ExecutionRequest, node flow.Node, c flow.SettleCommand) (flow.SettleCommand, error) {
	if node.PrerequisiteAnalysis == nil {
		return c, nil
	}
	if len(c.Outputs) != 1 || c.Outputs[0].Port != "repair_proposal" || c.Outcome != "analyzed" {
		return c, studio.ErrConflict
	}
	raw, err := prerequisiteProposalPayload(c.Outputs[0], q, *node.PrerequisiteAnalysis)
	if err != nil {
		c.Class, c.Outcome, c.Outputs = "parked", "", nil
		c.Reason = "invalid_prerequisite_proposal"
		source := node.PrerequisiteAnalysis.Source
		c.RemainingWork = fmt.Sprintf("Discard the rejected draft and redesign from preserved B. Source must be %s, Before must be %s, After must be %s, and ExpectedRevision must exactly match the new admission ExecutionGraph. Keep the original Goal, Task and authority.", source.Run, source.Node, source.After)
		return c, nil
	}
	c.Outputs[0].Payload, c.Outputs[0].Digest = raw, sha256.Sum256(raw)
	return c, nil
}

func prerequisiteProposalPayload(output flow.ArtifactOutput, q flow.ExecutionRequest, m flow.PrerequisiteAnalysisMaterial) ([]byte, error) {
	var envelope studio.LoopOutput
	if sha256.Sum256(output.Payload) != output.Digest || json.Unmarshal(output.Payload, &envelope) != nil {
		return nil, studio.ErrConflict
	}
	var p crew.RepairProposal
	d := json.NewDecoder(bytes.NewReader(envelope.Submission))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF || crew.ValidatePrerequisiteProposal(p) != nil || p.Summary != envelope.Summary {
		return nil, flow.ErrPrerequisite
	}
	raw, err := json.Marshal(p.Prerequisite)
	if err != nil {
		return nil, err
	}
	var design flow.PrerequisiteDesign
	if json.Unmarshal(raw, &design) != nil || design.Source != m.Source.Run || design.Before != m.Source.Node || design.After != m.Source.After || design.ExpectedRevision != q.ExecutionGraph {
		return nil, flow.ErrPrerequisite
	}
	return json.Marshal(p)
}

// C's captured implementation and its explanation travel together as the new
// immutable input. The original B claim/input/result bytes are never rewritten.
func attachPrerequisiteResolution(c *flow.SettleCommand, resolution string) error {
	if len(c.Outputs) != 1 || resolution == "" {
		return flow.ErrInvalidResult
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(c.Outputs[0].Payload, &payload); err != nil {
		return err
	}
	payload["Resolution"], _ = json.Marshal(resolution)
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	c.Outputs[0].Payload, c.Outputs[0].Digest = raw, sha256.Sum256(raw)
	return nil
}
