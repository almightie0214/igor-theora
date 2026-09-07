package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
)

// CodexStreamFailure is a bounded observation, never terminal or usage proof.
// Only fixed categories/kinds, ordinal indices and hashes leave the decoder.
type CodexStreamFailure struct {
	Revision, Phase, Category, Reason string
	EventKind, ItemKind               string
	FrameIndex                        int
	FrameSHA256                       *[32]byte `json:",omitempty"`
	FrameSource                       string    `json:",omitempty"`
	BytesRead, PrefixBytes            uint64
	PrefixSHA256                      [32]byte
	EOF                               bool
	TerminalMismatch                  *CodexTerminalMismatch `json:",omitempty"`
}

func codexStreamFailure(phase string, index int, raw []byte, err error) *CodexStreamFailure {
	d := &CodexStreamFailure{Revision: "codex-stream-failure", Phase: phase, FrameIndex: index, Category: "io", PrefixSHA256: sha256.Sum256(nil)}
	switch {
	case err == nil:
		d.Category = ""
	case errors.Is(err, ErrUnavailable):
		d.Category = "unsupported"
	case errors.Is(err, ErrConflict):
		d.Category = "invalid"
	case errors.Is(err, context.DeadlineExceeded):
		d.Category = "deadline"
	case errors.Is(err, context.Canceled):
		d.Category = "cancelled"
	}
	d.Reason = d.Category
	var reason *codexProtocolError
	if errors.As(err, &reason) {
		d.Reason = reason.reason
		d.TerminalMismatch = reason.terminal
	}
	if len(raw) == 0 {
		return d
	}
	hash := sha256.Sum256(raw)
	d.FrameSHA256 = &hash
	d.FrameSource = "event_json"
	if phase == "frame_parse" {
		d.FrameSource = "sse_frame"
	}
	var event struct {
		Type string
		Item struct{ Type string }
	}
	if json.Unmarshal(raw, &event) != nil {
		return d
	}
	d.EventKind = safeCodexEventKind(event.Type)
	if slices.Contains([]string{"message", "function_call", "reasoning", "custom_tool_call"}, event.Item.Type) {
		d.ItemKind = event.Item.Type
	}
	return d
}

type codexProtocolError struct {
	reason   string
	cause    error
	terminal *CodexTerminalMismatch
}

func (e *codexProtocolError) Error() string { return e.reason }
func (e *codexProtocolError) Unwrap() error { return e.cause }
func codexProtocolFailure(reason string, cause error) error {
	return &codexProtocolError{reason: reason, cause: cause}
}

func codexCaptureDiagnostic(decoded CodexDecodedInvocation, err error) *CodexStreamFailure {
	d := codexStreamFailure("capture_response", -1, nil, err)
	if observed := decoded.streamRead; observed != nil {
		d.BytesRead, d.PrefixBytes, d.PrefixSHA256, d.EOF = observed.BytesRead, observed.PrefixBytes, observed.PrefixSHA256, observed.EOF
	}
	return d
}

func safeCodexEventKind(kind string) string {
	if slices.Contains([]string{
		"response.created", "response.in_progress", "response.output_item.added", "response.output_item.done",
		"response.content_part.added", "response.content_part.done", "response.output_text.delta", "response.output_text.done",
		"response.function_call_arguments.delta", "response.function_call_arguments.done",
		"response.reasoning_summary_part.added", "response.reasoning_summary_part.done",
		"response.reasoning_summary_text.delta", "response.reasoning_summary_text.done",
		"response.reasoning_text.delta", "response.reasoning_text.done", "response.completed", "response.failed", "response.incomplete",
		"response.custom_tool_call_input.delta", "response.custom_tool_call_input.done", "responsesapi.websocket_timing",
		"codex.response.metadata", "response.metadata", "error",
	}, kind) {
		return kind
	}
	return "unrecognized"
}

func failedCodexDecode(phase string, index int, raw []byte, err error) (CodexDecodedInvocation, error) {
	return CodexDecodedInvocation{StreamFailure: codexStreamFailure(phase, index, raw, err)}, err
}

func (p *CodexSSEParser) observeBytes(chunk []byte) {
	if p.digest == nil {
		p.digest = sha256.New()
	}
	p.readBytes += uint64(len(chunk))
	n := min(len(chunk), MaxCodexWireBytes+1-int(p.digestBytes))
	p.digest.Write(chunk[:n])
	p.digestBytes += uint64(n)
}

func (p *CodexSSEParser) failureAt(phase string, raw []byte, err error) error {
	p.failure = codexStreamFailure(phase, len(p.frames), raw, err)
	return err
}

func (p *CodexSSEParser) diagnose(out CodexDecodedInvocation, phase string, err error, eof bool) (CodexDecodedInvocation, error) {
	d := out.StreamFailure
	if d == nil {
		d = p.failure
	}
	if d == nil {
		d = codexStreamFailure(phase, len(p.frames), nil, err)
	}
	detached := *d
	d = &detached
	d.BytesRead, d.PrefixBytes, d.EOF = p.readBytes, p.digestBytes, eof
	if p.digest != nil {
		copy(d.PrefixSHA256[:], p.digest.Sum(nil))
	} else {
		d.PrefixSHA256 = sha256.Sum256(nil)
	}
	if err != nil {
		out.StreamFailure = d
	} else {
		out.streamRead = d
	}
	return out, err
}
