package bridge

import (
	"context"
	"database/sql"
	"errors"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *developmentSession) bindFix(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	assignment, err := s.rt.root.flow.ReadFixAssignment(ctx, q)
	if err != nil {
		return b, err
	}
	source, err := s.rt.agents.store.NodeRunManifest(ctx, string(q.Project), assignment.Lineage.PreviousNodeRun)
	if err != nil {
		return b, err
	}
	if string(source.ID) != assignment.Lineage.PreviousRun {
		return b, studio.ErrConflict
	}
	m, err := s.workSession(ctx, q)
	if err == nil {
		b.FixPreviousLane = &source.Admission.Lane
		return s.bindWorkSession(ctx, q, b, m)
	}
	if !errors.Is(err, sql.ErrNoRows) || assignment.Mode != flow.IsolatedFixer {
		return b, err
	}
	b.FixPreviousLane = &source.Admission.Lane
	return s.claimScratch(ctx, q, b)
}

func (s *developmentSession) workSession(ctx context.Context, q flow.ExecutionRequest) (studio.RunManifest, error) {
	material, err := s.rt.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return studio.RunManifest{}, err
	}
	request, err := studioClaimRequest(q, material)
	if err != nil {
		return studio.RunManifest{}, err
	}
	return s.rt.agents.store.WorkSession(ctx, request)
}

func (s *developmentSession) bindWorkSession(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m studio.RunManifest) (AgentBinding, error) {
	w, err := s.rt.agents.store.WorkSessionWorkspace(ctx, m)
	if err != nil {
		return b, err
	}
	if w.GitRepository != b.Development.GitRepository {
		return b, studio.ErrConflict
	}
	if err = s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{w.Path, m.Admission.Execution.Scratch}, OperationKeys: []string{w.GitRepository}}); err != nil {
		return b, err
	}
	b.Crew, err = s.rt.root.crew.RestoreRequest(ctx, m.Admission.Crew, m.Admission.CrewDigest)
	if err != nil {
		return b, err
	}
	b.AutoCrew, b.AdmissionError, b.BudgetConductor = false, nil, nil
	b.Budget = m.Admission.Budget
	b.Development.Workspace = &w
	b.Execution = m.Admission.Execution
	return b, nil
}

func (s *developmentSession) claimScratch(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (AgentBinding, error) {
	authorize := func(ctx context.Context, path string) error {
		return s.rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
	}
	allocate := studio.AllocateScratch
	if q.ResumeExisting {
		allocate = studio.ReopenScratch
	}
	path, err := allocate(ctx, b.Execution.Scratch, q.RunID, authorize)
	if err != nil {
		return b, err
	}
	b.Execution.Scratch = path
	return b, nil
}
