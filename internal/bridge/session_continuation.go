package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (a *agentRuntime) continuedImplementationWorkspace(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (studio.WorktreeReceipt, error) {
	d := b.Development
	if b.ImplementationPrevious == nil || d.Workspace == nil {
		return studio.WorktreeReceipt{}, studio.ErrConflict
	}
	if err := studio.ValidateWorktreeReceipt(ctx, *d.Workspace); err != nil {
		return studio.WorktreeReceipt{}, err
	}
	if err := a.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{EffectKeys: []string{d.Repository}, WritePaths: []string{d.Workspace.Path}}); err != nil {
		return studio.WorktreeReceipt{}, err
	}
	return *d.Workspace, nil
}

func (s *developmentSession) bindImplementationContinuation(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	history, err := s.rt.agents.store.QueryExecution(ctx, string(q.Project), 0, 1)
	if err != nil {
		return b, err
	}
	m, err := s.sessionContinuation(ctx, q, history.Runs, studio.RunManifest{})
	if err != nil {
		return b, err
	}
	workspace, err := studio.ReadWorktreeReceipt(ctx, m.Admission.Execution.Workspace)
	if err != nil {
		return b, err
	}
	if workspace.Repository != b.Development.Repository {
		return b, studio.ErrConflict
	}
	if err = s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{workspace.Path, m.Admission.Execution.Scratch}, EffectKeys: []string{workspace.Repository}}); err != nil {
		return b, err
	}
	b.Crew, err = s.exactSessionCrew(ctx, m)
	if err != nil {
		return b, err
	}
	b.Execution, b.ImplementationPrevious, b.Development.Workspace = m.Admission.Execution, &m, &workspace
	return b, nil
}
