package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// ToolEffect is a bounded, source-linked projection of a durable receipt, never
// an instruction to repeat an operation. Unknown includes an intent without result.
type ToolEffect struct {
	LocalWriterEnded bool
	// Dispatch is the Run-scoped journal cursor; ExecutorDispatch links process stdio.
	Dispatch               string
	ExecutorDispatch       string
	Run                    AgentRunID
	Invocation, Call, Kind string
	RequestDigest          [32]byte
	ReceiptDigest          [32]byte
	Status                 ToolStatus
}

// AbsentToolEffectDigest proves only that this exact AgentRun/call has no native
// Tool intent in Studio. Flow separately requires an older executor epoch before
// it may treat that negative observation as confirmed no-effect.
func (s *Store) AbsentToolEffectDigest(ctx context.Context, lane LaneRef, run AgentRunID, kind, call string) (out [32]byte, err error) {
	if (kind != "file" && kind != "process") || !validKey(call) {
		return out, ErrConflict
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM studio_tool_calls WHERE run_id=? AND call_id=?) + (SELECT count(*) FROM studio_process_calls WHERE run_id=? AND call_id=?)`, run, call, run, call).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return ErrConflict
		}
		raw, err := json.Marshal(struct {
			Run        AgentRunID
			Kind, Call string
		}{run, kind, call})
		if err == nil {
			out = sha256.Sum256(raw)
		}
		return err
	})
	return out, err
}

// ToolEffects reads both executor journals in one snapshot. The cursor is the
// last Dispatch returned; callers authenticate Lane just as for Manifest.
func (s *Store) ToolEffects(ctx context.Context, lane LaneRef, run AgentRunID, after string, limit int) (out []ToolEffect, err error) {
	if limit < 1 || limit > 100 {
		return nil, errors.New("invalid effect query bound")
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if e := checkRun(ctx, tx, lane, run); e != nil {
			return e
		}
		var e error
		out, e = toolEffectsTx(ctx, tx, run, after, limit)
		return e
	})
	return
}

func toolEffectsTx(ctx context.Context, tx *sql.Tx, run AgentRunID, after string, limit int) ([]ToolEffect, error) {
	rows, err := tx.QueryContext(ctx, `SELECT identity,kind,call_id,receipt,request_digest FROM (
 SELECT 'tool/' || call_id AS identity,'file' AS kind,call_id,receipt,request_digest FROM studio_tool_calls WHERE run_id=?
 UNION ALL SELECT 'process/' || call_id,'process',call_id,receipt,NULL FROM studio_process_calls WHERE run_id=?
 ) WHERE identity>? ORDER BY identity LIMIT ?`, run, run, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ToolEffect
	for rows.Next() {
		var effect ToolEffect
		var raw, digest []byte
		if err = rows.Scan(&effect.Dispatch, &effect.Kind, &effect.Call, &raw, &digest); err != nil {
			return nil, err
		}
		effect.Run = run
		if err = decodeToolEffect(&effect, raw, digest); err != nil {
			return nil, err
		}
		out = append(out, effect)
	}
	return out, rows.Err()
}

// ToolQuarantine is translated by trusted composition to Flow.SettleCommand.
// It retains the admitted claim fence: a stale result cannot settle a new Run.
// CommandID/ResultID identify the whole Run's unknown-effect result, not a page.
type ToolQuarantine struct {
	Project, CommandID, ResultID, RunID, ClaimToken string
	Epoch                                           int64
	AgentRun                                        AgentRunID
	Class, EffectState, ReplayClass                 string
}

// ReconcileToolEffects reports uncertainty to Flow; it never releases resources,
// rewrites a receipt, infers success from a file/PID, or reexecutes an effect.
// The callback must be an idempotent Flow command installed by trusted composition.
// Call after executor admission has stopped/drained (including after restart).
// Callback failure is retryable with the same identity, including lost acknowledgments.
func (s *Store) ReconcileToolEffects(ctx context.Context, lane LaneRef, run AgentRunID, quarantine func(context.Context, ToolQuarantine) error) error {
	if quarantine == nil {
		return errors.New("Flow quarantine port required")
	}
	m, err := s.Manifest(ctx, lane, run)
	if err != nil {
		return err
	}
	for cursor := ""; ; {
		effects, e := s.ToolEffects(ctx, lane, run, cursor, 100)
		if e != nil {
			return e
		}
		for _, effect := range effects {
			if effect.Status != ToolEffectUnknown {
				continue
			}
			origin := m.Admission.Origin.WorkExecution
			if origin == nil {
				return errors.New("WorkExecution origin required")
			}
			id := fmt.Sprintf("tool-unknown-%x", sha256.Sum256([]byte(run)))
			return quarantine(ctx, ToolQuarantine{Project: string(origin.Project), CommandID: id, ResultID: id, RunID: origin.RunID, ClaimToken: origin.ClaimToken, Epoch: origin.Epoch, AgentRun: run, Class: "effect_unknown", EffectState: "unknown", ReplayClass: "unknown"})
		}
		if len(effects) < 100 {
			return nil
		}
		cursor = effects[len(effects)-1].Dispatch
	}
}

// A provider ToolCall identity cannot move between file and process executors.
func fenceToolExecutor(ctx context.Context, tx *sql.Tx, run AgentRunID, call string, process bool) error {
	if err := checkContextLoopFence(ctx, tx, run); err != nil {
		return err
	}
	table := "studio_process_calls"
	if process {
		table = "studio_tool_calls"
	}
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE run_id=? AND call_id=?`, run, call).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return ErrConflict
	}
	return nil
}

func decodeToolEffect(r *ToolEffect, raw, digest []byte) error {
	r.ReceiptDigest = sha256.Sum256(raw)
	if r.Kind == "process" {
		var p processReceipt
		if e := json.Unmarshal(raw, &p); e != nil {
			return e
		}
		if p.Run != r.Run || p.Call != r.Call {
			return ErrConflict
		}
		r.Invocation = p.Invocation
		r.ExecutorDispatch = p.Dispatch
		r.RequestDigest = p.RequestDigest
		r.Status = p.Status
		r.LocalWriterEnded = processWriterEnded(p)
	} else {
		var p ToolResult
		if e := json.Unmarshal(raw, &p); e != nil {
			return e
		}
		if p.Run != r.Run || p.Call != r.Call || len(digest) != 32 {
			return ErrConflict
		}
		r.Invocation = p.Invocation
		r.Status = p.Status
		r.LocalWriterEnded = p.WriterEnded
		copy(r.RequestDigest[:], digest)
	}
	if r.Status != ToolSucceeded && r.Status != ToolFailed && r.Status != ToolEffectUnknown {
		return errors.New("invalid effect receipt")
	}
	return nil
}
