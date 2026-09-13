package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

var ErrFileEvidenceMissing = errors.New("file confirmation requires retained request, workspace binding and executor-return evidence; absence or error text is not evidence")

type ConfirmFileToolCommand struct {
	Lane           LaneRef
	Run            AgentRunID
	Call           string
	OriginalDigest [32]byte
}

// ConfirmFileTool publishes a separate confirmed failure, never changes the
// original receipt and never repeats I/O. It only accepts the file owner's
// durable returned failure with known effects. Crash-in-syscall and historical
// uninstrumented records remain fenced. No caller-supplied no-effect assertion.
func (s *Store) ConfirmFileTool(ctx context.Context, c ConfirmFileToolCommand) (out ToolResult, err error) {
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		return out, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var original, requestDigest []byte
		if err := tx.QueryRowContext(ctx, `SELECT receipt,request_digest FROM studio_tool_calls WHERE run_id=? AND call_id=?`, c.Run, c.Call).Scan(&original, &requestDigest); err != nil {
			return err
		}
		if sha256.Sum256(original) != c.OriginalDigest {
			return ErrConflict
		}
		var initial ToolResult
		if json.Unmarshal(original, &initial) != nil || initial.Status != ToolEffectUnknown || initial.Run != c.Run || initial.Call != c.Call {
			return ErrConflict
		}
		raw, err := confirmedFileEvidence(ctx, tx, c, m, requestDigest, initial)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &out); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO studio_file_confirmations(run_id,call_id,original_digest,receipt) VALUES(?,?,?,?) ON CONFLICT(run_id,call_id) DO NOTHING`, c.Run, c.Call, c.OriginalDigest[:], raw)
		if err != nil {
			return err
		}
		return decodeConfirmedFileResult(ctx, tx, c.Run, c.Call, original, &out)
	})
	if err == nil {
		s.signalAvailability()
	}
	return
}

func confirmedFileEvidence(ctx context.Context, tx *sql.Tx, c ConfirmFileToolCommand, m RunManifest, digest []byte, initial ToolResult) ([]byte, error) {
	var request, raw []byte
	var workspace string
	err := tx.QueryRowContext(ctx, `SELECT e.request,e.workspace,r.receipt FROM studio_file_executions e JOIN studio_file_returns r USING(run_id,call_id) WHERE e.run_id=? AND e.call_id=?`, c.Run, c.Call).Scan(&request, &workspace, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrFileEvidenceMissing
	}
	if err != nil {
		return nil, err
	}
	d := sha256.Sum256(request)
	var call ToolCall
	var result ToolResult
	if !bytes.Equal(d[:], digest) || workspace != m.Admission.Execution.Workspace || json.Unmarshal(request, &call) != nil || json.Unmarshal(raw, &result) != nil {
		return nil, ErrConflict
	}
	if call.Run != c.Run || call.ID != c.Call || call.Lane != c.Lane || call.Invocation != initial.Invocation {
		return nil, ErrConflict
	}
	if err := validateFileReturn(c, call, result); err != nil {
		return nil, err
	}
	return raw, nil
}

func validateFileReturn(c ConfirmFileToolCommand, call ToolCall, result ToolResult) error {
	if result.Run != c.Run || result.Call != c.Call || result.Invocation != call.Invocation {
		return ErrConflict
	}
	if result.Status != ToolFailed || result.FileEffect == nil {
		return ErrFileEvidenceMissing
	}
	switch result.FileEffect.State {
	case "none", "directories", "files":
		return nil
	default:
		return ErrFileEvidenceMissing
	}
}

// All replay consumers use this projection while original journal bytes and
// their digest remain independently queryable and immutable under confirmation.
type fileReceiptReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func decodeConfirmedFileResult(ctx context.Context, tx fileReceiptReader, run AgentRunID, call string, original []byte, out *ToolResult) error {
	if err := json.Unmarshal(original, out); err != nil {
		return err
	}
	var digest, raw []byte
	err := tx.QueryRowContext(ctx, `SELECT original_digest,receipt FROM studio_file_confirmations WHERE run_id=? AND call_id=?`, run, call).Scan(&digest, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	d := sha256.Sum256(original)
	if !bytes.Equal(d[:], digest) || out.Status != ToolEffectUnknown {
		return ErrConflict
	}
	return json.Unmarshal(raw, out)
}
