package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) conflictFixCommand(q flow.ExecutionRequest, b AgentBinding, request studio.NodeRunRequest, crew studio.CrewMaterial) studio.ConflictFixCommand {
	workspace := *b.RepairWorkspace
	lease := studio.WorktreeLeasePort{Validate: func(ctx context.Context, origin studio.WorktreeOrigin, path string) error {
		if origin != workspace.Origin || path != workspace.Path {
			return studio.ErrConflict
		}
		return a.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
	}}
	return studio.ConflictFixCommand{Fix: studio.FixCommand{Request: request, Crew: crew, Budget: b.Budget, Execution: b.Execution, PreviousLane: *b.FixPreviousLane}, Workspace: workspace, Lease: lease}
}
