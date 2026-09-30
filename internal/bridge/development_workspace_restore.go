package bridge

import (
	"context"
	"errors"
	"os"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) restoreContinuationWorkspace(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) error {
	if q.WorkspaceSourceRun == "" {
		return nil
	}
	m, err := a.store.WorkExecutionManifest(ctx, string(q.Project), q.WorkspaceSourceRun)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(m.Admission.Execution.Workspace); err == nil {
		pending, err := studio.WorkSessionWorkspaceRestorePending(m)
		if err != nil || !pending {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	w, preserved, err := a.store.PreservedWorkSessionWorkspace(ctx, m)
	if err != nil {
		return err
	}
	if b.Development == nil || b.Development.GitRepository != w.GitRepository || preserved.Workflow != q.WorkflowRun {
		return studio.ErrConflict
	}
	return a.withDevelopmentEffect(ctx, q, w.GitRepository, "workspace", func() (bool, error) {
		err := studio.RestoreWorkflowWorkspace(ctx, w, preserved.Workflow, preserved.ContextKey, preserved.Command, a.developmentLease(q, w.Origin))
		return err == nil, err
	})
}
