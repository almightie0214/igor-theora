package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const implementationFinalizationSchema = `
CREATE TABLE IF NOT EXISTS studio_implementation_submissions(
 source_agent_run TEXT PRIMARY KEY REFERENCES studio_runs(run_id),
 source_work_execution TEXT NOT NULL UNIQUE, manifest_digest BLOB NOT NULL,
 output_digest BLOB NOT NULL, receipt BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS studio_implementation_finalizations(
 finalization_run TEXT PRIMARY KEY, source_agent_run TEXT NOT NULL REFERENCES studio_runs(run_id),
 source_work_execution TEXT NOT NULL, finalization_work_unit TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('active','completed')),
 attempt INTEGER NOT NULL CHECK(attempt>0), started_utc TEXT NOT NULL, receipt BLOB);
`

type ImplementationFinalizationReceipt struct {
	SourceAgentRun                                         AgentRunID
	SourceExecution, FinalizationWorkUnit, FinalizationRun string
	WallMilliseconds                                       uint64
	Attempt                                                uint64
	PriorWallUnknown                                       bool
	Reference                                              ImplementationReference
	Replayed                                               bool `json:",omitempty"`
}

func (s *Store) ReplayImplementationFinalization(ctx context.Context, submission ImplementationSubmission, finalization ImplementationFinalization) (receipt ImplementationFinalizationReceipt, found bool, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var source, sourceExecution, node, state string
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT source_agent_run,source_work_execution,finalization_work_unit,state,receipt FROM studio_implementation_finalizations WHERE finalization_run=?`, finalization.RunID).Scan(&source, &sourceExecution, &node, &state, &raw)
		if errors.Is(err, sql.ErrNoRows) || state == "active" {
			return nil
		}
		if err != nil {
			return err
		}
		if source != string(submission.AgentRun) || sourceExecution != submission.WorkExecution || node != finalization.WorkUnit || state != "completed" || json.Unmarshal(raw, &receipt) != nil {
			return ErrConflict
		}
		receipt.Replayed, found = true, true
		return nil
	})
	return receipt, found, err
}

func (s *Store) ReconcileImplementationFinalization(ctx context.Context, run string) (digest [32]byte, found bool, err error) {
	var raw []byte
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var state string
		err := tx.QueryRowContext(ctx, `SELECT state,receipt FROM studio_implementation_finalizations WHERE finalization_run=?`, run).Scan(&state, &raw)
		if errors.Is(err, sql.ErrNoRows) || state == "active" {
			return nil
		}
		if err != nil {
			return err
		}
		if state != "completed" {
			return ErrConflict
		}
		var receipt ImplementationFinalizationReceipt
		if json.Unmarshal(raw, &receipt) != nil || receipt.FinalizationRun != run || receipt.Reference == (ImplementationReference{}) {
			return ErrConflict
		}
		found = true
		return nil
	})
	if err != nil || !found {
		return digest, found, err
	}
	return sha256.Sum256(raw), true, nil
}

func (s *Store) BeginImplementationFinalization(ctx context.Context, submission ImplementationSubmission, finalization ImplementationFinalization) (receipt ImplementationFinalizationReceipt, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var source, node, state string
		var attempt uint64
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT source_agent_run,finalization_work_unit,state,attempt,receipt FROM studio_implementation_finalizations WHERE finalization_run=?`, finalization.RunID).Scan(&source, &node, &state, &attempt, &raw)
		if err == nil {
			if source != string(submission.AgentRun) || node != finalization.WorkUnit {
				return ErrConflict
			}
			if state == "completed" {
				if json.Unmarshal(raw, &receipt) != nil {
					return ErrConflict
				}
				receipt.Replayed = true
				return nil
			}
			receipt.Attempt = attempt + 1
			_, err = tx.ExecContext(ctx, `UPDATE studio_implementation_finalizations SET attempt=? WHERE finalization_run=? AND state='active'`, receipt.Attempt, finalization.RunID)
			return err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		receipt.Attempt = 1
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_implementation_finalizations VALUES(?,?,?,?, 'active',1,?,NULL)`, finalization.RunID, submission.AgentRun, submission.WorkExecution, finalization.WorkUnit, time.Now().UTC().Format(time.RFC3339Nano))
		return err
	})
	return receipt, err
}

func (s *Store) CompleteImplementationFinalization(ctx context.Context, submission ImplementationSubmission, finalization ImplementationFinalization, wall uint64, ref ImplementationReference) (out ImplementationFinalizationReceipt, err error) {
	out = ImplementationFinalizationReceipt{SourceAgentRun: submission.AgentRun, SourceExecution: submission.WorkExecution, FinalizationWorkUnit: finalization.WorkUnit, FinalizationRun: finalization.RunID, WallMilliseconds: wall, Reference: ref}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var state string
		var attempt uint64
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT state,attempt,receipt FROM studio_implementation_finalizations WHERE finalization_run=? AND source_agent_run=? AND source_work_execution=? AND finalization_work_unit=?`, finalization.RunID, submission.AgentRun, submission.WorkExecution, finalization.WorkUnit).Scan(&state, &attempt, &raw); err != nil {
			return err
		}
		if state == "completed" {
			if json.Unmarshal(raw, &out) != nil || out.Reference != ref {
				return ErrConflict
			}
			out.Replayed = true
			return nil
		}
		out.Attempt = attempt
		out.PriorWallUnknown = attempt > 1
		budget, err := loadRunBudget(ctx, tx, submission.AgentRun)
		if err != nil {
			return err
		}
		budget.WallMilliseconds = saturatedAdd(budget.WallMilliseconds, wall)
		if err = saveBudget(ctx, tx, submission.AgentRun, &budget); err != nil {
			return err
		}
		raw, err = json.Marshal(out)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE studio_implementation_finalizations SET state='completed',receipt=? WHERE finalization_run=? AND state='active'`, raw, finalization.RunID)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil || count != 1 {
			return errors.Join(ErrConflict, err)
		}
		return nil
	})
	return out, err
}
