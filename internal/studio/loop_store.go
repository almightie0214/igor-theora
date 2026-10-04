package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
)

const loopSchemaSQL = `CREATE TABLE IF NOT EXISTS studio_loops(
 run_id TEXT PRIMARY KEY REFERENCES studio_runs(run_id), request BLOB NOT NULL, result BLOB,
 state TEXT NOT NULL DEFAULT 'executing', phase TEXT NOT NULL DEFAULT 'prepare',
 cursor INTEGER NOT NULL DEFAULT 0, owner BLOB, checkpoint TEXT NOT NULL DEFAULT '',
 checkpoint_digest BLOB, reason BLOB);
`

// LoopResult preserves the exact submission and invocation references. An absent
// durable result means interrupted execution, never permission to rerun effects.
type LoopResult struct {
	Stopped           *StoppedWorkEvidence `json:",omitempty"`
	cursor            *int64
	owner             *CallExecutionClaim
	InvocationOrdinal uint64
	WaitReasons       []string `json:",omitempty"`
	Run               AgentRunID
	ManifestDigest    [32]byte
	Outcome           string
	Output            *LoopOutput
	OutputDigest      [32]byte
	Dispatches        []string
	Calls             []string
	ContextView       string
	ContextBinding    InvocationContextBinding
	Progress          ProgressCheckpoint
	Budget            *BudgetSummary
}

func (s *Store) beginLoop(ctx context.Context, c LoopCommand) (r LoopResult, fresh bool, err error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return r, false, err
	}
	err = s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, c.Lane, c.Run); e != nil {
			return e
		}
		var old, result []byte
		e := tx.QueryRowContext(ctx, `SELECT request,result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&old, &result)
		if e == nil {
			if !sameLoopCaller(old, raw, c.CodexComposition) || len(result) == 0 {
				return ErrConflict
			}
			return json.Unmarshal(result, &r)
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if c.CodexComposition {
			if e = freshCodexPreparation(ctx, tx, c.Run); e != nil {
				return e
			}
		}
		r.Budget, e = claimRunBudget(ctx, tx, c.Run)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_loops(run_id,request,owner) VALUES(?,?,?)`, c.Run, raw, canonicalLoopOwner(c.Claim))
		fresh = e == nil
		return e
	})
	return
}

// saveLoop seals the returned and durable result from the same canonical output
// bytes. No output has no digest, including when settlement removed a submission.
func (s *Store) saveLoop(ctx context.Context, r *LoopResult) (err error) {
	defer func() {
		if err == nil {
			r.owner = nil
			r.cursor = nil
		}
	}()
	r.OutputDigest = [32]byte{}
	if r.Output != nil {
		raw, err := json.Marshal(r.Output)
		if err != nil {
			return err
		}
		r.OutputDigest = sha256.Sum256(raw)
	}
	var prepared *preparedRunLogBatch
	if r.Output != nil && len(r.Dispatches) != 0 {
		dispatch := r.Dispatches[len(r.Dispatches)-1]
		var invocation string
		prepareErr := s.db.QueryRowContext(ctx, `SELECT json_extract(evidence,'$.Operation.Binding.Invocation') FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=? AND dispatch=?`, r.Run, dispatch).Scan(&invocation)
		if prepareErr != nil && !errors.Is(prepareErr, sql.ErrNoRows) {
			return prepareErr
		}
		if prepareErr == nil {
			status := r.Outcome
			if status == "" {
				status = "completed"
			}
			observation := publicRunLogUpdate("item/"+dispatch+"/submission", invocation, "item", dispatch+"/submission", "submission", "", status)
			observation.Text = r.Output.Summary
			value, prepareErr := prepareRunLogUpdate(r.Run, dispatch, observation)
			if prepareErr != nil {
				return prepareErr
			}
			prepared = &value
		}
	}
	var publication runLogCommit
	return s.loopTransactionAfterCommit(ctx, func(tx *sql.Tx) error {
		if e := checkContextLoopFence(ctx, tx, r.Run); e != nil {
			return e
		}
		if e := checkLoopFence(ctx, tx, r.Run, r.owner, r.cursor); e != nil {
			return e
		}
		if e := mergeTerminalBudget(ctx, tx, r); e != nil {
			return e
		}
		if e := saveBudget(ctx, tx, r.Run, r.Budget); e != nil {
			return e
		}
		raw, e := json.Marshal(r)
		if e != nil {
			return e
		}
		result, e := tx.ExecContext(ctx, `UPDATE studio_loops SET result=?,state='terminal',phase=CASE WHEN ? THEN phase ELSE 'terminal' END WHERE run_id=? AND result IS NULL`, raw, runtimeInvestigationOutcome(r.Outcome), r.Run)
		if e != nil {
			return e
		}
		count, e := result.RowsAffected()
		if e != nil {
			return e
		}
		if count != 1 {
			return ErrConflict
		}
		_, e = tx.ExecContext(ctx, `UPDATE studio_lane_messages SET state='rejected',reason='run_closed' WHERE run_id=? AND state='waiting'`, r.Run)
		if e != nil || prepared == nil {
			return e
		}
		return publication.appendPreparedTx(ctx, tx, *prepared)
	}, func() { publication.publishLocked(s) })
}

func sameLoopCaller(old, raw []byte, codex bool) bool {
	if !codex {
		return string(old) == string(raw)
	}
	var previous, current LoopCommand
	if decodeLoopCaller(old, &previous) != nil || decodeLoopCaller(raw, &current) != nil {
		return false
	}
	canonical, _ := json.Marshal(previous)
	if !bytes.Equal(canonical, old) {
		return false
	}
	return sameWaitingCommand(previous, current)
}

func decodeLoopCaller(raw []byte, out *LoopCommand) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return ErrConflict
	}
	return nil
}

func sameWaitingCommand(c, old LoopCommand) bool {
	c.NativeRequestDigest, old.NativeRequestDigest = "", ""
	a, _ := json.Marshal(c)
	b, _ := json.Marshal(old)
	return bytes.Equal(a, b)
}

// Seal only execution metadata from the caller; accounting/actions are reread
// under the same transaction as terminal persistence.
func mergeTerminalBudget(ctx context.Context, tx *sql.Tx, r *LoopResult) error {
	if r.Budget == nil {
		return nil
	}
	current, err := loadRunBudget(ctx, tx, r.Run)
	if err != nil {
		return err
	}
	if current.Identity != r.Budget.Identity || !runBudgetSettled(current) {
		return ErrConflict
	}
	current.WallMilliseconds = max(current.WallMilliseconds, r.Budget.WallMilliseconds)
	current.Checkpoint, current.CheckpointRun = r.Budget.Checkpoint, r.Budget.CheckpointRun
	current.Reason, current.Resumable = r.Budget.Reason, r.Budget.Resumable
	current.TokenAssessment = r.Budget.TokenAssessment
	current.RemainingWork = r.Budget.RemainingWork
	r.Budget = &current
	return nil
}
