package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"slices"
)

type durableToolEvidence struct {
	result ToolResult
	body   []byte
	kind   string
}

// reopenToolSource is the source-authorization seam for durable Tool evidence.
// Cross-Run reads stay closed until a current Context View can bind the exact
// origin, range, execution scopes, Crew authority and reviewer isolation.
func (s *Store) reopenToolSource(ctx context.Context, current RunManifest, origin AgentRunID, call string, offset, limit int) (out []byte, err error) {
	if current.ID == "" || origin != current.ID || !validKey(call) || offset < 0 || limit < 1 || limit > MaxToolOutputBytes {
		return nil, ErrConflict
	}
	allowed, err := s.toolSourceAvailable(ctx, current, false)
	if err != nil || !allowed {
		if err != nil {
			return nil, err
		}
		return nil, permissionDeniedError(errors.New("source Tool denied"))
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		evidence, e := loadStoredToolEvidence(ctx, tx, origin, call)
		if e != nil {
			return e
		}
		if !settledToolStatus(evidence.result.Status) {
			return ErrConflict
		}
		if offset > len(evidence.body) {
			return ErrConflict
		}
		out = slices.Clone(evidence.body[offset : offset+min(limit, len(evidence.body)-offset)])
		return nil
	})
	return out, err
}

func (s *Store) toolSourceAvailable(ctx context.Context, current RunManifest, requireCurrent bool) (bool, error) {
	if current.Admission.Review != nil {
		return false, nil
	}
	names, err := s.admittedToolNames(ctx, current, requireCurrent)
	return slices.Contains(names, "source.read"), err
}

func loadStoredToolEvidence(ctx context.Context, tx *sql.Tx, run AgentRunID, call string) (durableToolEvidence, error) {
	var raw, body []byte
	err := tx.QueryRowContext(ctx, `SELECT receipt,source FROM studio_tool_calls WHERE run_id=? AND call_id=?`, run, call).Scan(&raw, &body)
	if err == nil {
		return validateStoredToolEvidence(run, call, "file", raw, body)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return durableToolEvidence{}, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT receipt FROM studio_process_calls WHERE run_id=? AND call_id=?`, run, call).Scan(&raw); err != nil {
		return durableToolEvidence{}, err
	}
	result, err := consumptionOriginal("process", raw)
	if err != nil {
		return durableToolEvidence{}, ErrConflict
	}
	return validateStoredToolEvidence(run, call, "process", raw, result.Output)
}

func validateStoredToolEvidence(run AgentRunID, call, kind string, raw, body []byte) (durableToolEvidence, error) {
	result, err := consumptionOriginal(kind, raw)
	if err != nil || result.Run != run || result.Call != call || !validStoredToolStatus(result.Status) {
		return durableToolEvidence{}, ErrConflict
	}
	if settledToolStatus(result.Status) && !validSettledToolEvidence(result, body) {
		return durableToolEvidence{}, ErrConflict
	}
	return durableToolEvidence{result: result, body: body, kind: kind}, nil
}

func validSettledToolEvidence(result ToolResult, body []byte) bool {
	return result.Size == len(body) && result.Digest == sha256.Sum256(body) && bytes.HasPrefix(body, result.Output)
}

func settledToolStatus(status ToolStatus) bool {
	return status == ToolSucceeded || status == ToolFailed
}

func validStoredToolStatus(status ToolStatus) bool {
	return settledToolStatus(status) || status == ToolEffectUnknown
}
