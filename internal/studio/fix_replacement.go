package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
)

// The Flow-authenticated retry chain is independent of the parked checkpoint.
// Never discover predecessors by account head: only these exact attempts may
// advance accounting. The run budget claim still fences the head atomically.
func (s *Store) admitFixReplacement(ctx context.Context, c AdmissionCommand) (RunManifest, error) {
	q := c.Origin.WorkExecution
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		seen := map[string]bool{}
		for _, execution := range q.ReplacedRuns {
			if execution == q.RunID || seen[execution] {
				return ErrConflict
			}
			seen[execution] = true
			prior, err := replacementManifest(ctx, tx, q.Project, execution)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			} // Crash before Studio admission.
			if err != nil {
				return err
			}
			if err = validateFixReplacement(c, prior); err != nil {
				return err
			}
			var raw []byte
			err = tx.QueryRowContext(ctx, `SELECT result FROM studio_loops WHERE run_id=?`, prior.ID).Scan(&raw)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			} // No loop means no account/effect claim.
			if err != nil {
				return err
			}
			if err = priorBudgetTerminal(ctx, tx, prior.ID); err != nil {
				return err
			}
			var result LoopResult
			if json.Unmarshal(raw, &result) != nil || result.Run != prior.ID || result.ManifestDigest != prior.Digest {
				return ErrConflict
			}
			if prior.Admission.Budget.PreviousRun != c.Budget.PreviousRun {
				return ErrConflict
			}
			c.Budget.PreviousRun = prior.ID
		}
		return nil
	})
	if err != nil {
		return RunManifest{}, err
	}
	return s.Admit(ctx, c)
}

func replacementManifest(ctx context.Context, tx *sql.Tx, project, execution string) (m RunManifest, err error) {
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT run_id,admission FROM studio_runs WHERE project=? AND work_execution=?`, project, execution).Scan(&m.ID, &raw)
	if err == nil {
		err = decodeManifest(m.ID, raw, &m)
	}
	return
}

func validateFixReplacement(c AdmissionCommand, m RunManifest) error {
	p, q := m.Admission.Origin.WorkExecution, c.Origin.WorkExecution
	if p == nil || p.Project != q.Project || p.Goal != q.Goal || p.Task != q.Task || p.WorkUnit != q.WorkUnit {
		return ErrConflict
	}
	if p.ContinuationRun != q.ContinuationRun || !reflect.DeepEqual(p.Inputs, q.Inputs) {
		return ErrConflict
	}
	f := m.Admission.Fix
	if f == nil || f.AssignmentDigest != c.fix.AssignmentDigest || f.BudgetIdentity != c.fix.BudgetIdentity || f.Mode != c.fix.Mode {
		return ErrConflict
	}
	if !continuationCrewAllowed(m, LoopResult{}, c.Crew) || m.Admission.Execution.Workspace != c.Execution.Workspace {
		return ErrConflict
	}
	return nil
}
