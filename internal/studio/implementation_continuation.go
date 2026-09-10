package studio

import (
	"context"
	"database/sql"
	"reflect"
)

// Explicit Flow continuation preserves the same implementation workspace/Lane
// and cumulative budget. It does not authorize replay of a crashed or unknown
// effect. The budget terminal fence is checked before admission and dispatch.
func (s *Store) AdmitImplementationContinuation(ctx context.Context, c AdmissionCommand) (RunManifest, error) {
	q := c.Origin.NodeRun
	if q == nil || q.ContinuationRun == "" {
		return RunManifest{}, ErrConflict
	}
	previous, err := s.implementationPredecessor(ctx, *q)
	if err != nil {
		return RunManifest{}, err
	}
	if c.Lane != previous.Admission.Lane || c.Execution != previous.Admission.Execution || c.Crew.digest != previous.Admission.CrewDigest {
		return RunManifest{}, ErrConflict
	}
	c.Budget.PreviousRun = previous.ID
	return s.Admit(ctx, c)
}

func (s *Store) implementationPredecessor(ctx context.Context, q NodeRunRequest) (RunManifest, error) {
	var m RunManifest
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		m, err = replacementManifest(ctx, tx, q.Project, q.ContinuationRun)
		if err != nil {
			return err
		}
		p := m.Admission.Origin.NodeRun
		if p == nil || p.Goal != q.Goal || p.Task != q.Task || p.Node != q.Node || p.ExecutorKey != q.ExecutorKey {
			return ErrConflict
		}
		if m.Admission.Fix != nil || m.Admission.Review != nil || !reflect.DeepEqual(p.Inputs, q.Inputs) {
			return ErrConflict
		}
		return priorBudgetTerminal(ctx, tx, m.ID)
	})
	return m, err
}

func (s *Store) CaptureContinuedImplementation(ctx context.Context, m RunManifest, w WorktreeReceipt, commit string, lease WorktreeLeasePort) (ImplementationReference, error) {
	current, err := s.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil {
		return ImplementationReference{}, err
	}
	if current.Digest != m.Digest || m.Admission.Origin.NodeRun == nil {
		return ImplementationReference{}, ErrConflict
	}
	q := *m.Admission.Origin.NodeRun
	previous, err := s.implementationPredecessor(ctx, q)
	if err != nil {
		return ImplementationReference{}, err
	}
	if previous.Admission.Execution.Workspace != w.Path || m.Admission.Execution != previous.Admission.Execution || m.Admission.CrewDigest != previous.Admission.CrewDigest {
		return ImplementationReference{}, ErrConflict
	}
	if w.Origin.Project != q.Project || w.Origin.Goal != q.Goal || w.Origin.Task != q.Task || w.Origin.Node != q.Node {
		return ImplementationReference{}, ErrConflict
	}
	ref, err := CaptureImplementation(ctx, ImplementationCommand{Worktree: w, Commit: commit}, lease)
	if err != nil {
		return ref, err
	}
	artifact, err := ReadImplementation(ctx, w.Repository, ref)
	if err != nil {
		return ref, err
	}
	artifact.Provenance = ImplementationProvenance{Project: q.Project, Goal: q.Goal, Task: q.Task, Node: q.Node, RunID: q.RunID, Epoch: q.Epoch, WorktreeOwner: w.Owner}
	return retainImplementation(ctx, w.Repository, artifact)
}
