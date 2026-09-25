package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"
)

var ErrContextCapacity = errors.New("parked: context_capacity_exceeded")

const ContextCapacityExceeded InvocationOutcome = "context_capacity_exceeded"

// Local context evidence is an estimate of the encoded invocation envelope.
type ContextMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ContextObservation struct {
	Policy string
	// Projection bytes count decoded public content only. EnvelopeBytes and
	// EstimatedInputTokens remain separate final-encoding dimensions.
	PreProjectionPublicItems int
	PreProjectionPublicBytes uint64
	ProjectedPublicItems     int
	ProjectedPublicBytes     uint64
	ProjectionSource         string `json:",omitempty"`
	EnvelopeBytes            int
	EstimatedInputTokens     int
	ReserveTokens            int
	ContextTokens            int
	ReserveSource            string `json:",omitempty"`
	PrivateContext           string `json:",omitempty"`
	// encoded_envelope_only is not a complete decoded-context token estimate.
	EstimateScope string `json:",omitempty"`
}

// ToolContextMessage projects the stored receipt, never caller-supplied output.
// Protected context keeps explicit causal provenance. source.read reopens the
// full durable original.
func (s *Store) ToolContextMessage(ctx context.Context, lane LaneRef, run AgentRunID, call string, excerptBytes int) (ContextMessage, error) {
	if excerptBytes < 0 || excerptBytes > MaxToolOutputBytes {
		return ContextMessage{}, ErrConflict
	}
	var r ToolResult
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		var raw, source []byte
		if err := tx.QueryRowContext(ctx, `SELECT receipt,source FROM studio_tool_calls WHERE run_id=? AND call_id=?`, run, call).Scan(&raw, &source); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return err
		}
		if r.Run != run || r.Call != call {
			return ErrConflict
		}
		if r.Status == ToolSucceeded && (r.Size != len(source) || r.Digest != sha256.Sum256(source)) {
			return ErrConflict
		}
		r.Output = r.Output[:min(len(r.Output), excerptBytes)]
		for len(r.Output) > 0 && !utf8.Valid(r.Output) {
			r.Output = r.Output[:len(r.Output)-1]
		}
		r.Truncated = r.Size > len(r.Output)
		return nil
	})
	if err != nil {
		return ContextMessage{}, err
	}
	payload := struct {
		Receipt   ToolResult
		ExactOpen string
	}{r, fmt.Sprintf("source.read Source=%s (same Run; bounded Offset/Limit)", call)}
	raw, err := json.Marshal(payload)
	return ContextMessage{Role: "user", Content: string(raw)}, err
}
