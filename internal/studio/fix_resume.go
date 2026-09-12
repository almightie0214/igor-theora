package studio

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Artifact provenance remains pinned to the assignment. ContinuationRun is the
// independently authenticated Flow park lineage, never a caller-selected head.
func (s *Store) resumeFix(ctx context.Context, c FixCommand, a FixAssignmentMaterial, implementation RunManifest) (RunManifest, error) {
	var prior RunManifest
	var result LoopResult
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT run_id,admission FROM studio_runs WHERE project=? AND node_run=?`, c.Request.Project, c.Request.ContinuationRun).Scan(&prior.ID, &raw); err != nil {
			return err
		}
		if err := decodeManifest(prior.ID, raw, &prior); err != nil {
			return err
		}
		if err := validateFixResume(c, implementation, prior); err != nil {
			return err
		}
		if err := priorBudgetTerminal(ctx, tx, prior.ID); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT result FROM studio_loops WHERE run_id=?`, prior.ID).Scan(&raw); err != nil {
			return err
		}
		if json.Unmarshal(raw, &result) != nil || result.Run != prior.ID || result.ManifestDigest != prior.Digest || result.Outcome == "completed" {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return RunManifest{}, err
	}
	evidence := FixAdmission{AssignmentDigest: prior.Admission.Fix.AssignmentDigest, Mode: a.Mode, PreviousRun: prior.ID, PreviousManifest: prior.Digest, BudgetIdentity: budgetIdentity(implementation.Admission), Checkpoint: result.Progress, Resumed: true}
	// A zero-step park can report the account's older private checkpoint. Keep
	// only context already admitted to this Lane, not the accounting projection.
	if result.Progress.Step == 0 && result.Budget.CheckpointRun != prior.ID {
		c.Request.Checkpoint = prior.Admission.Origin.NodeRun.Checkpoint
	}
	c.Budget.PreviousRun = prior.ID
	next := AdmissionCommand{fix: &evidence, Lane: prior.Admission.Lane, Origin: ExecutionOrigin{Kind: OriginNodeRun, NodeRun: &c.Request}, Crew: c.Crew, Budget: c.Budget, Execution: c.Execution, ContextView: prior.Admission.ContextView}
	if err := s.recoverWorkLane(ctx, &next, prior); err != nil {
		return RunManifest{}, err
	}
	return s.admitFixReplacement(ctx, next)
}

func validateFixResume(c FixCommand, implementation, prior RunManifest) error {
	p, q := prior.Admission.Origin.NodeRun, c.Request
	if p == nil || p.Project != q.Project || p.Goal != q.Goal || p.Task != q.Task || p.Node != q.Node || p.RunID == q.RunID {
		return ErrConflict
	}
	f := prior.Admission.Fix
	digest := q.Material.Inputs["assignment"].Digest
	if _, conflictDigest, err := conflictFixAssignment(q); err == nil {
		digest = conflictDigest
	}
	if f == nil || f.AssignmentDigest != digest || f.BudgetIdentity != budgetIdentity(implementation.Admission) {
		return ErrConflict
	}
	if c.Crew.digest != prior.Admission.CrewDigest || c.Execution.Workspace != prior.Admission.Execution.Workspace {
		return ErrConflict
	}
	return nil
}
