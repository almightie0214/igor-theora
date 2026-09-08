package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Assignment JSON alone cannot authorize continuation. Authenticate the accepted
// source Review or conflict command before crossing into Studio's Lane owner.
func (a *agentRuntime) admitFix(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, request studio.NodeRunRequest, captured studio.CrewMaterial) (studio.RunManifest, error) {
	if b.FixPreviousLane == nil {
		return studio.RunManifest{}, studio.ErrConflict
	}
	material, err := a.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return studio.RunManifest{}, err
	}
	if material.Node.ConflictRepair != nil {
		if _, err = a.root.flow.ReadConflictRepair(ctx, q); err != nil {
			return studio.RunManifest{}, err
		}
		if b.RepairWorkspace == nil {
			return studio.RunManifest{}, studio.ErrConflict
		}
		return a.store.AdmitConflictFix(ctx, a.conflictFixCommand(q, b, request, captured))
	}
	if _, err := a.root.flow.ReadFixAssignment(ctx, q); err != nil {
		return studio.RunManifest{}, err
	}
	return a.store.AdmitFix(ctx, studio.FixCommand{Request: request, Crew: captured, Budget: b.Budget, Execution: b.Execution, PreviousLane: *b.FixPreviousLane})
}
