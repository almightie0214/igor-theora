package bridge

import (
	"context"
	"database/sql"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) openImplementationWorkspace(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, material flow.ClaimMaterial) (studio.WorktreeReceipt, error) {
	request, err := studioClaimRequest(q, material)
	if err != nil {
		return studio.WorktreeReceipt{}, err
	}
	var recovered *studio.WorktreeReceipt
	if b.ImplementationPrevious == nil {
		w, err := a.recoveredDevelopmentWorkspace(ctx, q, b.Development)
		if err == nil {
			recovered = &w
		} else if !errors.Is(err, sql.ErrNoRows) {
			return studio.WorktreeReceipt{}, err
		}
	}
	return a.store.OpenImplementationWorkspace(ctx, workWorkspaceCommand(request, b), b.Development.IntegrationGitTarget, recovered, func(ctx context.Context, paths []string) error {
		return a.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: paths, OperationKeys: []string{b.Development.GitRepository}})
	})
}
