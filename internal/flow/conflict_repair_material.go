package flow

import (
	"context"
	"database/sql"
)

// ReadConflictRepair authenticates the live Fix claim and returns the sealed
// conflict assignment, not a fabricated Review assignment. A Studio adapter must
// revalidate PreviousRun against the predecessor manifest and retain M6 Fix
// authority, Lane/checkpoint and usage fences before any execution.
func (r Root) ReadConflictRepair(ctx context.Context, q ExecutionRequest) (ConflictRepairMaterial, error) {
	material, err := r.ReadClaimMaterial(ctx, q)
	if err != nil {
		return ConflictRepairMaterial{}, err
	}
	m := material.Node.ConflictRepair
	if m == nil || m.Command.Assignment == nil {
		return ConflictRepairMaterial{}, ErrConflictRepair
	}
	implementation, proposal := material.Inputs["implementation"], material.Inputs["assignment"]
	if m.Command.Project != q.Project || m.Command.Goal != q.Goal || m.Command.Task != q.Task || m.Implementation != implementation.Binding || m.ImplementationDigest != implementation.Digest || proposal.Binding.ID != m.Command.ProposalArtifact || proposal.Digest != m.Command.ProposalDigest {
		return ConflictRepairMaterial{}, ErrConflictRepair
	}
	return *m, nil
}

func validateConflictRepairClaim(ctx context.Context, tx *sql.Tx, task Task, project ProjectKey, id NodeID) error {
	for _, node := range task.Graph.Nodes {
		if node.ID != id || node.ConflictRepair == nil {
			continue
		}
		m := node.ConflictRepair
		_, g, snapshot, err := loadDevelopmentSnapshot(ctx, tx, ExecutionRequest{Project: project, Goal: m.Source.Goal, Task: task.ID}, 1)
		if err != nil {
			return err
		}
		if err := validateAnalysisSource(m.Source, g, snapshot); err != nil {
			return err
		}
		return validateAnalysisEffects(ctx, tx, m.Source, g)
	}
	return nil
}
