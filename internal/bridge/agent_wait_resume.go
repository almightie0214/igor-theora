package bridge

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"reflect"
)

func (a *agentRuntime) resumedRunManifest(ctx context.Context, q flow.ExecutionRequest) (studio.RunManifest, error) {
	material, err := a.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return studio.RunManifest{}, err
	}
	m, err := a.store.WorkExecutionManifest(ctx, string(q.Project), q.RunID)
	if err != nil {
		return m, err
	}
	n := m.Admission.Origin.WorkExecution
	if n == nil || n.RunID != q.RunID || n.Project != string(q.Project) || n.WorkUnit != string(q.WorkUnit) || n.Task != string(q.Task) || n.Goal != string(q.Goal) || n.ExecutorKey != q.ExecutorKey {
		return studio.RunManifest{}, studio.ErrConflict
	}
	if err = a.validateRetainedClaim(ctx, q, material, m); err != nil {
		return studio.RunManifest{}, err
	}
	request, err := a.root.crew.RestoreRequest(ctx, m.Admission.Crew, m.Admission.CrewDigest)
	if err != nil {
		return studio.RunManifest{}, fmt.Errorf("retained Crew snapshot: %w", err)
	}
	snapshot, err := a.assignedCrew(ctx, q, request)
	if err != nil || snapshot.Digest() != m.Admission.CrewDigest {
		return studio.RunManifest{}, fmt.Errorf("retained work assignment: %w", errors.Join(studio.ErrConflict, err))
	}
	return m, nil
}

func (a *agentRuntime) validateRetainedClaim(ctx context.Context, q flow.ExecutionRequest, material flow.ClaimMaterial, m studio.RunManifest) error {
	selected, err := a.root.flow.WorkContextAdmission(ctx, q)
	if err != nil || m.Admission.SessionPreparation == nil || selected.Session != m.Admission.Session || selected.Revision != m.Admission.SessionSelection.Revision || selected.Preparation != m.Admission.SessionPreparation.ID || selected.HandoffDigest != m.Admission.SessionPreparation.Digest {
		return errors.Join(studio.ErrConflict, err)
	}
	if p := m.Admission.Review; p != nil {
		var gate flow.ReviewGateEvidence
		if err := developmentInput(material, "gate", &gate); err != nil {
			return err
		}
		if p.Specification != material.TaskObjective {
			return studio.ErrConflict
		}
		return validateDevelopmentReviewPacket(ctx, m.Admission.Execution.Workspace, material, p)
	}
	expected, err := studioClaimRequest(q, material)
	if err != nil {
		return err
	}
	bindSelectionRequest(&expected, selected)
	prior := m.Admission.Origin.WorkExecution
	expected.Epoch, expected.ClaimToken = prior.Epoch, prior.ClaimToken
	if m.Admission.Fix != nil {
		// Studio seals the source checkpoint and correction instructions at Fix
		// admission; these are not fields copied from the current Flow claim.
		expected.Checkpoint, expected.RemainingWork = prior.Checkpoint, prior.RemainingWork
	}
	if !reflect.DeepEqual(expected, *prior) {
		return studio.ErrConflict
	}
	return nil
}
func (s *developmentSession) bindWaitingRun(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	m, err := s.rt.agents.resumedRunManifest(ctx, q)
	if err != nil {
		return b, err
	}
	b.Execution = m.Admission.Execution
	b.AutoCrew, b.AdmissionError, b.BudgetConductor = false, nil, nil
	b.Budget = m.Admission.Budget
	b.Crew, err = s.rt.root.crew.RestoreRequest(ctx, m.Admission.Crew, m.Admission.CrewDigest)
	if err != nil {
		return b, err
	}
	var repository string
	if b.Development != nil {
		repository = b.Development.GitRepository
	}
	plan, err := s.rt.agents.store.PlanAdmittedWorkspace(ctx, m, repository)
	if err != nil {
		return b, err
	}
	if err = s.rt.agents.validateWorkWorkspace(ctx, q, plan); err != nil {
		return b, err
	}
	if b.Development != nil {
		b.Development.Workspace = plan.Workspace
	}
	return b, nil
}
func (a *agentRuntime) resumedModelScope(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (studio.RunManifest, studio.WorktreeReceipt, *studio.ToolEffectAuthority, error) {
	m, err := a.resumedRunManifest(ctx, q)
	if err != nil {
		return m, studio.WorktreeReceipt{}, nil, err
	}
	var w studio.WorktreeReceipt
	if b.Development.Stage != flow.DevelopmentReview {
		plan, planErr := a.store.PlanAdmittedWorkspace(ctx, m, b.Development.GitRepository)
		if planErr != nil || plan.Workspace == nil {
			return m, w, nil, errors.Join(studio.ErrConflict, planErr)
		}
		if err = a.validateWorkWorkspace(ctx, q, plan); err != nil {
			return m, w, nil, err
		}
		w = *plan.Workspace
	}
	return m, w, nil, nil
}
