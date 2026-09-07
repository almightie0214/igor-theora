package studio

import (
	"context"
	"crypto/sha256"
	"io"
	"regexp"
	"slices"
	"time"
)

const maxCodexErrorBytes = 64 << 10

// CodexHTTPError is diagnostic evidence only. It never asserts no dispatch,
// remote termination or measured usage. Raw messages/headers are not retained.
type CodexHTTPError struct {
	Revision, Source  string
	PrefixSHA256      [32]byte
	PrefixBytes       int
	BodyComplete      bool
	ReadState         string
	Type, Code, Param string
}

func readCodexHTTPError(ctx context.Context, body io.ReadCloser) *CodexHTTPError {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	done, joined := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(joined)
		select {
		case <-ctx.Done():
			_ = body.Close()
		case <-done:
		}
	}()
	raw, err := io.ReadAll(io.LimitReader(body, maxCodexErrorBytes+1))
	close(done)
	<-joined
	defer clear(raw)
	o := &CodexHTTPError{Revision: "codex-http-error-v1", Source: "http_response_body", ReadState: "complete", BodyComplete: err == nil && len(raw) <= maxCodexErrorBytes}
	if err != nil {
		o.ReadState = "read_failed"
	}
	if len(raw) > maxCodexErrorBytes {
		o.ReadState = "truncated"
		raw = raw[:maxCodexErrorBytes]
	}
	o.PrefixBytes, o.PrefixSHA256 = len(raw), sha256.Sum256(raw)
	if o.BodyComplete {
		decodeCodexHTTPError(raw, o)
	}
	return o
}

var codexErrorParam = regexp.MustCompile(`^(model|instructions|input|tools|stream|store|include|reasoning|service_tier|parallel_tool_calls)$|^(tools|input)(\[[0-9]{1,5}\]|\.[0-9]{1,5})\.(name|type|parameters|arguments)$|^reasoning\.effort$`)

func decodeCodexHTTPError(raw []byte, o *CodexHTTPError) {
	var wire struct {
		Error struct{ Type, Code, Param string }
	}
	if strictOAuthJSON(raw, &wire) != nil {
		return
	}
	// Enumerations and field-path grammar prevent provider echoes from persisting
	// credentials, user identities or arbitrary model-generated error messages.
	if slices.Contains([]string{"invalid_request_error", "authentication_error", "permission_error", "rate_limit_error", "server_error"}, wire.Error.Type) {
		o.Type = wire.Error.Type
	}
	if slices.Contains([]string{"invalid_value", "invalid_type", "invalid_request_error", "missing_required_parameter", "unsupported_parameter", "model_not_found", "context_length_exceeded", "rate_limit_exceeded", "insufficient_quota", "invalid_api_key"}, wire.Error.Code) {
		o.Code = wire.Error.Code
	}
	if codexErrorParam.MatchString(wire.Error.Param) {
		o.Param = wire.Error.Param
	}
}
