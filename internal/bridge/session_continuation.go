package bridge

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *developmentSession) bindImplementationContinuation(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	work, err := s.rt.root.flow.QueryWorkRequirement(ctx, q)
	if err != nil {
		return b, err
	}
	request, err := studioClaimRequest(q, work.Material)
	if err != nil {
		return b, err
	}
	if err = s.rt.agents.store.PrepareWaitingWorkContinuation(ctx, request); err != nil {
		return b, fmt.Errorf("prepare waiting work continuation: %w", err)
	}
	if err = s.rt.agents.restoreContinuationWorkspace(ctx, q, b); err != nil {
		return b, err
	}
	p, err := s.rt.agents.store.PlanWorkWorkspace(ctx, workWorkspaceCommand(request, b))
	if err != nil {
		return b, err
	}
	if p.Session == nil {
		return b, sql.ErrNoRows
	}
	if p.Workspace == nil || p.Session.Admission.Fix != nil || p.Session.Admission.Review != nil {
		return b, studio.ErrConflict
	}
	if err = s.rt.agents.validateWorkWorkspace(ctx, q, p); err != nil {
		return b, err
	}
	b, err = s.bindContinuationCrew(ctx, q, b, *p.Session)
	b.Budget, b.Execution = p.Session.Admission.Budget, p.Execution
	b.Development.Workspace, b.ImplementationPrevious = p.Workspace, p.Session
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
	b, err = s.bindContinuationCrew(ctx, q, b, m)
	b.Budget = m.Admission.Budget
	b.Execution = m.Admission.Execution
	return b, err
}

// A new attempt uses Flow's current assignment and Crew authority. Session
// history and accounting are retained independently of the executing Agent.
func (s *developmentSession) bindContinuationCrew(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, previous studio.RunManifest) (AgentBinding, error) {
	b, err := s.rt.agents.prepareWorkCrew(ctx, q, b)
	b.AutoCrew, b.AdmissionError, b.BudgetConductor = false, nil, nil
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
