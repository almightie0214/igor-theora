package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

type FileToolRecovery struct {
	Original            ToolResult
	OriginalDigest      [32]byte
	RequestRetained     bool
	ExecutorReturned    bool
	Returned            *ToolResult
	LastPhase, LastPath string
	Confirmed           bool
	MissingEvidence     string
}

// A query reports evidence availability, not a inferred no-effect verdict.
func (s *Store) FileToolRecovery(ctx context.Context, lane LaneRef, run AgentRunID, call string) (out FileToolRecovery, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, run, call).Scan(&raw); err != nil {
			return err
		}
		out.OriginalDigest = sha256.Sum256(raw)
		if err := json.Unmarshal(raw, &out.Original); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_file_executions WHERE run_id=? AND call_id=?),EXISTS(SELECT 1 FROM studio_file_returns WHERE run_id=? AND call_id=?),EXISTS(SELECT 1 FROM studio_file_confirmations WHERE run_id=? AND call_id=?)`, run, call, run, call, run, call).Scan(&out.RequestRetained, &out.ExecutorReturned, &out.Confirmed); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx, `SELECT phase,path FROM studio_file_boundaries WHERE run_id=? AND call_id=? ORDER BY sequence DESC LIMIT 1`, run, call).Scan(&out.LastPhase, &out.LastPath)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !out.RequestRetained || !out.ExecutorReturned {
			out.MissingEvidence = ErrFileEvidenceMissing.Error()
		}
		if out.ExecutorReturned {
			if err := tx.QueryRowContext(ctx, `SELECT receipt FROM studio_file_returns WHERE run_id=? AND call_id=?`, run, call).Scan(&raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &out.Returned); err != nil {
				return err
			}
			if out.Returned.Status == ToolEffectUnknown {
				out.MissingEvidence = "executor returned uncertain filesystem effects; no authoritative settlement evidence"
			}
		}
		return nil
	})
	return
}
