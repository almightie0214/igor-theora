package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

func (e *AgentExecutor) completeCodexPreparation(ctx context.Context, c LoopCommand, r LoopResult, v ContextView) (LoopResult, error) {
	if !c.CodexComposition || v.State != "parked" {
		return r, ErrConflict
	}
	if c.NativeRequestDigest != "" && (v.CommonDigest == nil || fmt.Sprintf("%x", *v.CommonDigest) != c.NativeRequestDigest) {
		return r, ErrConflict
	}
	head, err := e.store.ContextHead(ctx, c.Lane, c.Run)
	if err != nil || head.ID != v.ID {
		return r, ErrConflict
	}
	stopped, err := e.store.nativeBudgetStop(ctx, c, &r)
	if err != nil {
		return r, err
	}
	r.ContextView = v.ID
	signal := v.Reason
	if stopped {
		// The no-send view proves reservation disposition; it does not
		// replace the independently established lifetime-budget outcome.
		signal = r.Budget.Reason
	} else {
		r.Outcome = v.Reason
	}
	r.Progress = newProgressTracker(c.Progress, v.ID).checkpoint
	r.Progress.Action, r.Progress.Signal = "suspend", signal
	if err = e.store.savePreparationProgress(ctx, c.Lane, c.Run, r.Progress); err != nil {
		return r, err
	}
	err = e.finishNativeLoop(ctx, c, &r)
	return r, err
}

// Preparation can commit its checkpoint before terminal persistence is lost.
// Replay only the exact original step-zero bytes, atomically with the read.
// General live progress insertion semantics and all effect fences are unchanged.
func (s *Store) savePreparationProgress(ctx context.Context, lane LaneRef, run AgentRunID, p ProgressCheckpoint) error {
	if p.Step != 0 {
		return ErrConflict
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		var old []byte
		err := tx.QueryRowContext(ctx, `SELECT checkpoint FROM studio_progress WHERE run_id=? AND step=0`, run).Scan(&old)
		if err == nil {
			if string(old) != string(raw) {
				return ErrConflict
			}
			return nil
		}
		if err != sql.ErrNoRows {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_progress(run_id,step,checkpoint) VALUES(?,0,?)`, run, raw)
		return err
	})
}

func contextParkTerminalMatches(r LoopResult, v ContextView) bool {
	if r.ContextView != v.ID {
		return false
	}
	if r.Outcome == v.Reason {
		return true
	}
	return r.Outcome == "budget_exhausted" && r.Budget != nil &&
		r.Progress.ContextView == v.ID && r.Progress.Action == "suspend" &&
		r.Progress.Signal == r.Budget.Reason &&
		(r.Budget.Reason == "time_limit" || r.Budget.Reason == "step_limit")
}
