package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// A changed execution identity or settled supervisory recovery receives a new
// Lane. Portable Session, workspace, checkpoint and usage remain unchanged.
func (s *Store) recoverWorkLane(ctx context.Context, c *AdmissionCommand, previous RunManifest) error {
	result, err := s.workSessionResult(ctx, previous)
	if err != nil {
		return err
	}
	changed := c.Lane.Agent != c.Crew.agent || c.Lane.RoleRevision != fmt.Sprintf("%x", c.Crew.contractDigest)
	recovery := result.Budget != nil && result.Budget.Reason == "token_supervision_recovery_required" && result.Budget.TokenAssessment != ""
	if !changed && !recovery {
		return nil
	}
	q := c.Origin.WorkExecution
	if q == nil || q.ContextSourceRun == "" {
		return ErrConflict
	}
	lane, err := s.CreateLane(ctx, c.Lane.Room, c.Crew.agent, fmt.Sprintf("%x", c.Crew.contractDigest), "recovered-"+q.RunID)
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
