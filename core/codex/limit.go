package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

const limitBodyCap = 64 << 10

// accountLimit reads at most 64KiB of a 429 and asks Options.Limit.
// A nil hook, a nil result, or a non-429 keeps the caller on the backoff path.
// The returned body is the capped bytes, used if this 429 is the retry limit.
func (c *Client) accountLimit(ctx context.Context, resp *http.Response, sendErr error, known []string) ([]byte, error) {
	if sendErr != nil || resp == nil || resp.Body == nil || resp.StatusCode != http.StatusTooManyRequests {
		return nil, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limitBodyCap))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, nil
	}
	if c.opts.Limit == nil {
		return raw, nil
	}
	stop := c.opts.Limit(resp.Header, raw)
	if stop == nil {
		return raw, nil
	}
	return raw, withLimitBody(stop, raw, limitSecrets(known, c.auth))
}

func withLimitBody(err error, raw []byte, secrets []string) error {
	body := safeBody(raw, secrets...)
	switch e := err.(type) {
	case *ErrAccountExhausted:
		out := *e
		out.Body = body
		return &out
	case *ErrProviderRejected:
		out := *e
		out.Body = body
		return &out
	default:
		return err
	}
}

func retryLimitResult(resp *http.Response, sendErr error, body []byte, secrets []string) error {
	if sendErr == nil && resp != nil && resp.StatusCode == http.StatusTooManyRequests {
		return &ErrAccountExhausted{Body: safeBody(body, secrets...)}
	}
	return fmt.Errorf("model request retry limit: %w", ErrProviderUnavailable)
}

func limitSecrets(known []string, auth *Auth) []string {
	secrets := append([]string{}, known...)
	if auth != nil {
		secrets = append(secrets, auth.secretValues()...)
	}
	return secrets
}

func codexAccountLimit(h http.Header, body []byte) error {
	kind, resets, ok := codexLimitFields(body)
	if !ok {
		return nil
	}
	switch kind {
	case "usage_limit_reached":
		until, valid := jsonUnix(resets)
		if !valid {
			until, _ = headerUnix(h.Get("x-codex-primary-reset-at"))
		}
		return &ErrAccountExhausted{Until: until}
	case "usage_not_included":
		return &ErrProviderRejected{Status: http.StatusTooManyRequests}
	default:
		return nil
	}
}

func codexLimitFields(body []byte) (string, json.RawMessage, bool) {
	var payload struct {
		Error struct {
			Type     string          `json:"type"`
			ResetsAt json.RawMessage `json:"resets_at"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &payload) != nil || payload.Error.Type == "" {
		return "", nil, false
	}
	return payload.Error.Type, payload.Error.ResetsAt, true
}

func jsonUnix(raw json.RawMessage) (time.Time, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return time.Time{}, false
	}
	var n int64
	if json.Unmarshal(raw, &n) != nil || n < 0 {
		return time.Time{}, false
	}
	return time.Unix(n, 0).UTC(), true
}

func headerUnix(value string) (time.Time, bool) {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 0 {
		return time.Time{}, false
	}
	return time.Unix(n, 0).UTC(), true
}
