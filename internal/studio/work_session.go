package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
)

// WorkSession opens the exact source selected by Flow's compact Session pointer.
// Missing admission is absence of work, never a reason to scan old attempts.
func (s *Store) WorkSession(ctx context.Context, q WorkExecutionRequest) (RunManifest, error) {
	return s.workSource(ctx, q, q.ContextSourceRun, true)
}

// WorkBudgetSource follows the exact retained work/accounting predecessor even
// when a new conversation deliberately has no transcript source.
func (s *Store) WorkBudgetSource(ctx context.Context, q WorkExecutionRequest) (RunManifest, error) {
	if q.ContextSourceRun != "" {
		return s.WorkSession(ctx, q)
	}
	return s.workSource(ctx, q, q.WorkspaceSourceRun, false)
}

func (s *Store) workSource(ctx context.Context, q WorkExecutionRequest, source string, contextSource bool) (RunManifest, error) {
	if source == "" {
		return RunManifest{}, sql.ErrNoRows
	}
	var assignment *FixAssignmentMaterial
	if q.Material != nil {
		if _, ok := q.Material.Inputs["assignment"]; ok {
			value, err := fixAssignment(q)
			if err != nil {
				return RunManifest{}, err
			}
			assignment = &value
		}
	}
	return s.readWorkSessionSource(ctx, q, source, assignment, contextSource)
}

func (s *Store) readWorkSessionSource(ctx context.Context, q WorkExecutionRequest, run string, assignment *FixAssignmentMaterial, contextSource bool) (RunManifest, error) {
	m, err := s.WorkExecutionManifest(ctx, q.Project, run)
	if err != nil {
		return RunManifest{}, err
	}
	if contextSource && m.Admission.Origin.WorkExecution.SessionPurpose != q.SessionPurpose {
		return RunManifest{}, ErrConflict
	}
	if err = validateWorkSource(q, m, assignment); err != nil {
		return RunManifest{}, err
	}
	_, err = s.workSourceResult(ctx, q, m)
	return m, err
}

func validateWorkSession(q WorkExecutionRequest, m RunManifest, a *FixAssignmentMaterial) error {
	p := m.Admission.Origin.WorkExecution
	if p == nil || p.SessionPurpose != q.SessionPurpose {
		return ErrConflict
	}
	return validateWorkSource(q, m, a)
}

func validateWorkSource(q WorkExecutionRequest, m RunManifest, a *FixAssignmentMaterial) error {
	p := m.Admission.Origin.WorkExecution
	if !sameWorkTask(q, p) || p.RunID == q.RunID {
		return ErrConflict
	}
	if p.WorkUnit != q.WorkUnit {
		if q.Material != nil {
			var unit struct {
				SourceWork                string
				InvestigationContinuation *struct{ SourceRun string }
			}
			if json.Unmarshal(q.Material.WorkUnit, &unit) == nil && unit.SourceWork == p.WorkUnit && unit.InvestigationContinuation != nil && unit.InvestigationContinuation.SourceRun == p.RunID {
				return nil
			}
		}
		return validateImplementationSession(m, a)
	}
	if p.ExecutorKey != q.ExecutorKey {
		return ErrConflict
	}
	if m.Admission.Review == nil && !reflect.DeepEqual(p.Inputs, q.Inputs) && !prerequisiteSessionInputs(q, *p) {
		return ErrConflict
	}
	return nil
}

func validateImplementationSession(m RunManifest, a *FixAssignmentMaterial) error {
	if a == nil || m.Admission.Origin.WorkExecution.RunID != a.Lineage.PreviousExecution || m.ID != AgentRunID(a.Lineage.PreviousRun) || m.Admission.Review != nil {
		return ErrConflict
	}
	return nil
}

// WorkSessionWorkspace reopens Studio allocation evidence and actual Git
// registration. A caller cannot replace the retained checkout with a new path.
func (s *Store) WorkSessionWorkspace(ctx context.Context, m RunManifest) (WorktreeReceipt, error) {
	stored, err := s.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil {
		return WorktreeReceipt{}, err
	}
	if stored.Digest != m.Digest || stored.Admission.Review != nil {
		return WorktreeReceipt{}, ErrConflict
	}
	w, err := ReadWorktreeReceipt(ctx, stored.Admission.Execution.Workspace)
	if err != nil {
		return w, err
	}
	q := stored.Admission.Origin.WorkExecution
	if q == nil || w.Origin.Project != q.Project || w.Origin.Goal != q.Goal || w.Origin.Task != q.Task {
		return WorktreeReceipt{}, ErrConflict
	}
	return w, ValidateWorktreeReceipt(ctx, w)
}

// sameWorkTask binds portable sources to one immutable owner task execution scope.
func sameWorkTask(q WorkExecutionRequest, p *WorkExecutionRequest) bool {
	return p != nil && p.Project == q.Project && p.Goal == q.Goal && p.Task == q.Task && p.WorkflowRun == q.WorkflowRun
}
