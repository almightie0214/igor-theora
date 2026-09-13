package studio

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"time"
)

//go:embed file_effect_schema.sql
var fileEffectSchema string

func (s *Store) fileExecutionContext(ctx context.Context, m RunManifest, c ToolCall, request []byte) (context.Context, error) {
	err := s.loopTransaction(ctx, func(tx *sql.Tx) error {
		if err := checkContextLoopFence(ctx, tx, c.Run); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO studio_file_executions(run_id,call_id,request,workspace) VALUES(?,?,?,?)`, c.Run, c.ID, request, m.Admission.Execution.Workspace)
		return err
	})
	trace := &fileEffectTrace{effect: FileEffect{State: "none"}}
	trace.record = func(phase, path string) error {
		return s.loopTransaction(ctx, func(tx *sql.Tx) error {
			if err := checkContextLoopFence(ctx, tx, c.Run); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO studio_file_boundaries(run_id,call_id,sequence,phase,path) SELECT ?,?,COALESCE(MAX(sequence),0)+1,?,? FROM studio_file_boundaries WHERE run_id=? AND call_id=?`, c.Run, c.ID, phase, path, c.Run, c.ID)
			return err
		})
	}
	return context.WithValue(ctx, fileEffectKey{}, trace), err
}

// A returned executor result is independent evidence that this call has stopped.
// Persist it before publishing the receipt, so a lost publication can be confirmed
// without inferring effects from current filesystem state or error text.
func (s *Store) persistFileResult(ctx context.Context, c ToolCall, r ToolResult, source []byte, returned bool) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if returned {
		err = s.transaction(persist, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(persist, `INSERT INTO studio_file_returns(run_id,call_id,receipt) VALUES(?,?,?)`, c.Run, c.ID, raw)
			return err
		})
		if err != nil {
			return err
		}
	}
	return s.transaction(persist, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(persist, `UPDATE studio_tool_calls SET receipt=?,source=? WHERE run_id=? AND call_id=? AND NOT EXISTS(SELECT 1 FROM studio_file_confirmations WHERE run_id=? AND call_id=?)`, raw, source, c.Run, c.ID, c.Run, c.ID)
		return err
	})
}
