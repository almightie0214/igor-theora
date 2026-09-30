package studio

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
)

// ResolveFixWorkspace selects only Flow-authenticated continuation/replacement
// identities. Selection is not admission: AdmitFix still validates the entire
// checkpoint, Crew, budget and replacement chain before model execution.
func (s *Store) ResolveFixWorkspace(ctx context.Context, q WorkExecutionRequest, previous LaneRef, implementation AgentRunID, supplied *WorktreeReceipt) (*WorktreeReceipt, error) {
	var prior RunManifest
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		ids := append([]string{}, q.ReplacedRuns...)
		if q.ContinuationRun != "" {
			ids = append([]string{q.ContinuationRun}, ids...)
		}
		for _, id := range ids {
			m, err := replacementManifest(ctx, tx, q.Project, id)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			p := m.Admission.Origin.WorkExecution
			if p == nil || p.Goal != q.Goal || p.Task != q.Task || p.WorkUnit != q.WorkUnit || m.Admission.Fix == nil {
				return ErrConflict
			}
			prior = m
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if prior.ID == "" && implementation != "" {
		prior, err = s.Manifest(ctx, previous, implementation)
		if err != nil {
			return nil, err
		}
	}
	if prior.ID == "" {
		return nil, nil
	}
	if supplied == nil || supplied.Path != prior.Admission.Execution.Workspace {
		return nil, ErrConflict
	}
	if supplied.Origin.Project != q.Project || supplied.Origin.Goal != q.Goal || supplied.Origin.Task != q.Task {
		return nil, ErrConflict
	}
	if err = ValidateWorktreeReceipt(ctx, *supplied); err != nil {
		return nil, err
	}
	return supplied, nil
}

// ValidateWorktreeReceipt reopens immutable allocation evidence and checks live
// physical checkout/Git registration before a reused checkout receives any Tool.
func ValidateWorktreeReceipt(ctx context.Context, r WorktreeReceipt) error {
	c := WorktreeCommand{Origin: r.Origin, GitRepository: r.GitRepository, Root: filepath.Dir(filepath.Dir(r.Path)), BaseCommit: r.BaseCommit}
	expected, slot, err := planWorktree(ctx, c)
	if err != nil {
		return err
	}
	actual, err := reopenWorktree(ctx, slot, expected)
	if err != nil {
		return err
	}
	if actual != r {
		return ErrConflict
	}
	return nil
}
