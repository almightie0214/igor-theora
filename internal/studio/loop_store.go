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

const loopSchemaSQL = `CREATE TABLE IF NOT EXISTS studio_loops(run_id TEXT PRIMARY KEY REFERENCES studio_runs(run_id), request BLOB NOT NULL, result BLOB);
CREATE TABLE studio_codex_waits(run_id TEXT PRIMARY KEY REFERENCES studio_runs(run_id), state TEXT NOT NULL CHECK(state IN ('waiting','executing')), snapshot BLOB NOT NULL);
`

// LoopResult preserves the exact submission and invocation references. An absent
// durable result means interrupted execution, never permission to rerun effects.
type LoopResult struct {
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
	Progress          ProgressCheckpoint
	Budget            *BudgetSummary
}

func (s *Store) beginLoop(ctx context.Context, c LoopCommand) (r LoopResult, fresh bool, err error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return r, false, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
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
		r.Budget, e = claimBudget(ctx, tx, c.Run)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `INSERT INTO studio_loops(run_id,request) VALUES(?,?)`, c.Run, raw)
		fresh = e == nil
		return e
	})
	return
}

// saveLoop seals the returned and durable result from the same canonical output
// bytes. No output has no digest, including when settlement removed a submission.
func (s *Store) saveLoop(ctx context.Context, r *LoopResult) error {
	r.OutputDigest = [32]byte{}
	if r.Output != nil {
		raw, err := json.Marshal(r.Output)
		if err != nil {
			return err
		}
		r.OutputDigest = sha256.Sum256(raw)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if e := saveBudget(ctx, tx, r.Run, r.Budget); e != nil {
			return e
		}
		if _, e := tx.ExecContext(ctx, `UPDATE studio_loops SET result=? WHERE run_id=? AND result IS NULL`, raw, r.Run); e != nil {
			return e
		}
		_, e := tx.ExecContext(ctx, `UPDATE studio_lane_messages SET state='rejected',reason='run_closed' WHERE run_id=? AND state='waiting'`, r.Run)
		return e
	})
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
