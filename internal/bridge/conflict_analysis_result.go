package bridge

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// A misconfigured analysis binding must be rejected before any model or Tool
// executes. Result validation alone would be too late to enforce the Role.
func validateAnalysisRole(m studio.RunManifest) error {
	r := m.Admission.Origin.WorkExecution
	if r == nil || r.Material == nil {
		return nil
	}
	var node flow.WorkUnit
	if json.Unmarshal(r.Material.WorkUnit, &node) != nil {
		return studio.ErrConflict
	}
	if node.Investigation == nil {
		return nil
	}
	var snapshot crew.SnapshotMaterial
	if json.Unmarshal(m.Admission.Crew, &snapshot) != nil || snapshot.Role.ID != crew.RoleConductor || snapshot.Role.Output != crew.OutputRepairProposal {
		return studio.ErrConflict
	}
	return nil
}

func (a *agentRuntime) captureInvestigationResult(ctx context.Context, q flow.ExecutionRequest, m studio.RunManifest, c flow.SettleCommand) (flow.SettleCommand, error) {
	if c.Class != "success" {
		return c, nil
	}
	material, err := a.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return c, err
	}
	if material.WorkUnit.Investigation == nil {
		return c, nil
	}
	return captureInvestigation(q, material, c)
}
