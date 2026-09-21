package bridge

import (
	"context"
	"database/sql"
	"errors"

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
	var routeChange bool
	if q.ContinuationRun != "" {
		previous, readErr := s.rt.root.flow.QueryRunDetail(ctx, q.Project, q.Goal, q.ContinuationRun)
		if readErr != nil {
			return b, readErr
		}
		routeChange = previous.Reason == "model_capability_options_unavailable"
	}
	if routeChange {
		b, err = s.rt.agents.prepareWorkCrew(ctx, q, b)
	} else {
		b.Crew, err = s.rt.root.crew.RestoreRequest(ctx, p.Session.Admission.Crew, p.Session.Admission.CrewDigest)
	}
	b.AutoCrew, b.AdmissionError, b.BudgetConductor = false, nil, nil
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
