package studio

import (
	"context"
	"database/sql"
	"reflect"
)

// WorkSession opens the exact source selected by Flow's compact Session pointer.
// Missing admission is absence of work, never a reason to scan old attempts.
func (s *Store) WorkSession(ctx context.Context, q NodeRunRequest) (RunManifest, error) {
	if q.SessionSourceRun == "" {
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
	return s.readWorkSessionSource(ctx, q, q.SessionSourceRun, assignment)
}

func (s *Store) readWorkSessionSource(ctx context.Context, q NodeRunRequest, run string, assignment *FixAssignmentMaterial) (RunManifest, error) {
	m, err := s.NodeRunManifest(ctx, q.Project, run)
	if err != nil {
		return RunManifest{}, err
	}
	if err = validateWorkSession(q, m, assignment); err != nil {
		return RunManifest{}, err
	}
	_, err = s.workSessionResult(ctx, m)
	return m, err
}

func validateWorkSession(q NodeRunRequest, m RunManifest, a *FixAssignmentMaterial) error {
	p := m.Admission.Origin.NodeRun
	if p == nil || p.Project != q.Project || p.Goal != q.Goal || p.Task != q.Task || p.RunID == q.RunID || p.WorkflowRun != q.WorkflowRun || p.SessionPurpose != q.SessionPurpose {
		return ErrConflict
	}
	if p.Node != q.Node {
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
	if a == nil || m.Admission.Origin.NodeRun.RunID != a.Lineage.PreviousNodeRun || m.ID != AgentRunID(a.Lineage.PreviousRun) || m.Admission.Review != nil {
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
	q := stored.Admission.Origin.NodeRun
	if q == nil || w.Origin.Project != q.Project || w.Origin.Goal != q.Goal || w.Origin.Task != q.Task {
		return WorktreeReceipt{}, ErrConflict
	}
	return w, ValidateWorktreeReceipt(ctx, w)
}
