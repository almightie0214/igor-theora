package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Only a settled supervisory recovery result can request a fresh Lane. The
// employee, Role, workspace, checkpoint and cumulative budget remain unchanged.
func (s *Store) recoverWorkLane(ctx context.Context, c *AdmissionCommand, previous RunManifest) error {
	result, err := s.workSessionResult(ctx, previous)
	if err != nil {
		return err
	}
	if result.Budget == nil || result.Budget.Reason != "token_supervision_recovery_required" || result.Budget.TokenAssessment == "" {
		return nil
	}
	q := c.Origin.NodeRun
	if q == nil || q.ContinuationRun == "" {
		return ErrConflict
	}
	lane, err := s.CreateLane(ctx, c.Lane.Room, c.Crew.agent, c.Lane.RoleRevision, "recovered-"+q.RunID)
	if err != nil {
		return err
	}
	c.Lane = lane
	return nil
}

func (s *Store) workSessionResult(ctx context.Context, m RunManifest) (out LoopResult, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT result FROM studio_loops WHERE run_id=?`, m.ID).Scan(&raw); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		if json.Unmarshal(raw, &out) != nil || out.Run != m.ID || out.ManifestDigest != m.Digest {
			return ErrConflict
		}
		return priorBudgetTerminal(ctx, tx, m.ID)
	})
	return
}
