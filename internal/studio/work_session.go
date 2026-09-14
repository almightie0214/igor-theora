package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
)

// WorkSession selects only predecessor identities sealed in a Flow request.
// It is also a read-only planning port: the returned execution scope lets Flow
// reserve the actual prior workspace/scratch before a continuation is claimed.
// Callers authenticate the Flow request; Studio validates its own lineage/effects.
func (s *Store) WorkSession(ctx context.Context, q NodeRunRequest) (RunManifest, error) {
	ids, assignment, err := workSessionSources(q)
	if err != nil {
		return RunManifest{}, err
	}
	if q.ContinuationRun != "" {
		if _, err := s.readWorkSessionSource(ctx, q, q.ContinuationRun, assignment); err != nil {
			return RunManifest{}, errors.Join(ErrConflict, err)
		}
	}
	for i := len(ids) - 1; i >= 0; i-- {
		m, err := s.readWorkSessionSource(ctx, q, ids[i], assignment)
		if errors.Is(err, sql.ErrNoRows) && m.ID == "" {
			continue
		}
		if err != nil {
			return m, err
		}
		return m, err
	}
	return RunManifest{}, sql.ErrNoRows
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

func workSessionSources(q NodeRunRequest) ([]string, *FixAssignmentMaterial, error) {
	var assignment *FixAssignmentMaterial
	var ids []string
	if q.Material != nil {
		if _, ok := q.Material.Inputs["assignment"]; ok {
			a, err := workSessionAssignment(q)
			if err != nil {
				return nil, nil, err
			}
			assignment = &a
			if a.Mode == "original_implementer_resume" {
				ids = append(ids, a.Lineage.PreviousNodeRun)
			}
		}
	}
	if q.ContinuationRun != "" {
		ids = append(ids, q.ContinuationRun)
	}
	ids = append(ids, q.ReplacedRuns...)
	return ids, assignment, nil
}

func workSessionAssignment(q NodeRunRequest) (FixAssignmentMaterial, error) {
	var node struct{ ConflictRepair json.RawMessage }
	if json.Unmarshal(q.Material.Node, &node) != nil {
		return FixAssignmentMaterial{}, ErrConflict
	}
	if len(node.ConflictRepair) != 0 {
		a, _, err := conflictFixAssignment(q)
		return a, err
	}
	return fixAssignment(q)
}

func validateWorkSession(q NodeRunRequest, m RunManifest, a *FixAssignmentMaterial) error {
	p := m.Admission.Origin.NodeRun
	if p == nil || p.Project != q.Project || p.Goal != q.Goal || p.Task != q.Task || p.RunID == q.RunID {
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
