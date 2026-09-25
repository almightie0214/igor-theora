package studio

import (
	"context"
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
	StablePrefixDigest       [32]byte
	CacheBindingDigest       [32]byte
	EnvelopeBytes            int
	EstimatedInputTokens     int
	ReserveTokens            int
	ContextTokens            int
	ReserveSource            string `json:",omitempty"`
	PrivateContext           string `json:",omitempty"`
	// encoded_envelope_only is not a complete decoded-context token estimate.
	EstimateScope string `json:",omitempty"`
}

func mergeProjectionObservation(final, projection ContextObservation) ContextObservation {
	final.PreProjectionPublicItems = projection.PreProjectionPublicItems
	final.PreProjectionPublicBytes = projection.PreProjectionPublicBytes
	final.ProjectedPublicItems = projection.ProjectedPublicItems
	final.ProjectedPublicBytes = projection.ProjectedPublicBytes
	final.ProjectionSource = projection.ProjectionSource
	return final
}

// ToolContextMessage projects the stored receipt, never caller-supplied output.
// Protected context keeps explicit causal provenance. source.read reopens the
// full durable original.
func (s *Store) ToolContextMessage(ctx context.Context, lane LaneRef, run AgentRunID, call string, excerptBytes int) (ContextMessage, error) {
	if excerptBytes < 0 || excerptBytes > MaxToolOutputBytes {
		return ContextMessage{}, ErrConflict
	}
	m, err := s.Manifest(ctx, lane, run)
	if err != nil {
		return ContextMessage{}, err
	}
	var evidence durableToolEvidence
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var e error
		evidence, e = loadStoredToolEvidence(ctx, tx, run, call)
		return e
	})
	if err != nil {
		return ContextMessage{}, err
	}
	r := evidence.result
	r.Output = r.Output[:min(len(r.Output), excerptBytes)]
	for len(r.Output) > 0 && !utf8.Valid(r.Output) {
		r.Output = r.Output[:len(r.Output)-1]
	}
	r.Truncated = r.Size > len(r.Output)
	exactOpen, err := s.toolSourceAvailable(ctx, m, true)
	if err != nil {
		return ContextMessage{}, err
	}
	payload := struct {
		Receipt   ToolResult
		ExactOpen string
	}{Receipt: r}
	if exactOpen {
		payload.ExactOpen = fmt.Sprintf("source.read Source=%s (same Run; bounded Offset/Limit)", call)
	}
	raw, err := json.Marshal(payload)
	return ContextMessage{Role: "user", Content: string(raw)}, err
}
