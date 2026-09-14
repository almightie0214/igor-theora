package bridge

import (
	"context"
	"database/sql"
	"errors"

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
	if err := a.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{OperationKeys: []string{d.GitRepository}, WritePaths: []string{d.Workspace.Path}}); err != nil {
		return studio.WorktreeReceipt{}, err
	}
	return *d.Workspace, nil
}

func (s *developmentSession) bindImplementationContinuation(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	m, err := s.workSession(ctx, q)
	if err != nil {
		return b, err
	}
	b, err = s.bindWorkSession(ctx, q, b, m)
	if err == nil {
		b.ImplementationPrevious = &m
	}
	return b, err
}

func (s *developmentSession) bindReviewSession(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	m, err := s.workSession(ctx, q)
	if err != nil {
		return b, err
	}
	if m.Admission.Review == nil {
		return b, studio.ErrConflict
	}
	if err = s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{m.Admission.Execution.Scratch}}); err != nil {
		return b, err
	}
	b.Crew, err = s.rt.root.crew.RestoreRequest(ctx, m.Admission.Crew, m.Admission.CrewDigest)
	b.AutoCrew, b.AdmissionError, b.BudgetConductor = false, nil, nil
	b.Budget = m.Admission.Budget
	b.Execution = m.Admission.Execution
	return b, err
}

func (s *developmentSession) bindContinuation(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, bool, error) {
	var next AgentBinding
	var err error
	switch b.Development.Stage {
	case flow.DevelopmentImplement:
		next, err = s.bindImplementationContinuation(ctx, q, b)
	case flow.DevelopmentReview:
		next, err = s.bindReviewSession(ctx, q, b)
	default:
		return b, false, nil
	}
	if errors.Is(err, sql.ErrNoRows) && q.ContinuationRun == "" {
		return b, false, nil
	}
	return next, true, err
}
