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

const ContextCapacityExceeded ChatOutcome = "context_capacity_exceeded"
const ContextPolicyRevision = "serialized-byte-upper-bound-v1"

// inputFramingReserveTokens is the shared context, token and cost admission
// margin for server-side framing, beyond one token per serialized JSON byte.
// It is an estimate only; actual usage accounting never charges this reserve.
const inputFramingReserveTokens = 4096

// ContextObservation measures the exact JSON sent, including escaping and framing.
// The supported text tokenizer uses byte tokens: one token per serialized byte is
// deliberately conservative. A fixed margin covers server-side message framing.
// This policy never drops protected messages to manufacture capacity.
type ContextObservation struct {
	Policy               string
	EnvelopeBytes        int
	EstimatedInputTokens int
	ReserveTokens        int
	ContextTokens        int
	ReserveSource        string `json:",omitempty"`
	PrivateContext       string `json:",omitempty"`
	// encoded_envelope_only is not a complete decoded-context token estimate.
	EstimateScope string `json:",omitempty"`
}

func MeasureContext(input ChatInput, body []byte) (ContextObservation, error) {
	spec, err := ResolveModel("openai", input.Model, input.Required)
	if err != nil {
		return ContextObservation{}, err
	}
	// Completion reserve includes visible and reasoning tokens, with an
	// additional estimator uncertainty reserve for input framing.
	if input.MaxOutputTokens <= 0 || input.MaxOutputTokens > spec.MaxOutputTokens {
		return ContextObservation{}, ErrConflict
	}
	reserve := input.MaxOutputTokens + inputFramingReserveTokens
	observation := ContextObservation{Policy: ContextPolicyRevision, EnvelopeBytes: len(body), EstimatedInputTokens: len(body), ReserveTokens: reserve, ContextTokens: spec.ContextTokens}
	if reserve > spec.ContextTokens || len(body) > spec.ContextTokens-reserve {
		return observation, ErrContextCapacity
	}
	return observation, nil
}

// ToolContextMessage projects the stored receipt, never caller-supplied output.
// The text-only adapter receives explicit causal provenance rather than claiming
// native Tool protocol support. source.read reopens the full durable original.
func (s *Store) ToolContextMessage(ctx context.Context, lane LaneRef, run AgentRunID, call string, excerptBytes int) (ChatMessage, error) {
	if excerptBytes < 0 || excerptBytes > MaxToolOutputBytes {
		return ChatMessage{}, ErrConflict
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
		return ChatMessage{}, err
	}
	payload := struct {
		Receipt   ToolResult
		ExactOpen string
	}{r, fmt.Sprintf("source.read Source=%s (same Run; bounded Offset/Limit)", call)}
	raw, err := json.Marshal(payload)
	return ChatMessage{Role: "user", Content: string(raw)}, err
}
