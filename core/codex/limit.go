package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

const limitBodyCap = 64 << 10

// A nil result, or a non-429, keeps the caller on the backoff path.
func (c *Client) quotaLimit(ctx context.Context, resp *http.Response, sendErr error, known []string, q *Quota) error {
	if sendErr != nil || resp == nil || resp.Body == nil || resp.StatusCode != http.StatusTooManyRequests {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limitBodyCap))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return nil
	}
	var stop error
	if c.opts.Limit != nil {
		stop = c.opts.Limit(resp.Header, raw)
	}
	if stop == nil && q != nil && quotaFull(*q) {
		stop = &ErrQuotaReached{}
	}
	if reached, ok := stop.(*ErrQuotaReached); ok && q != nil {
		reached.Quota = *q
	}
	if stop == nil {
		return nil
	}
	return withLimitBody(stop, raw, limitSecrets(known, c.auth))
}

func quotaFull(q Quota) bool {
	for _, w := range q.Windows {
		if w.UsedPercent >= 100 {
			return true
		}
	}
	return false
}

func withLimitBody(err error, raw []byte, secrets []string) error {
	body := safeBody(raw, secrets...)
	switch e := err.(type) {
	case *ErrQuotaReached:
		out := *e
		out.Body = body
		return &out
	case *ErrCreditExhausted:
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

func retryLimitResult() error {
	return fmt.Errorf("model request retry limit: %w", ErrProviderUnavailable)
}

func (c *Client) headerQuota(resp *http.Response, sendErr error, model string) *Quota {
	if sendErr != nil || resp == nil || c.opts.QuotaFromHeaders == nil {
		return nil
	}
	if resp.StatusCode != http.StatusTooManyRequests && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		return nil
	}
	if q, ok := c.opts.QuotaFromHeaders(resp.Header, model); ok {
		return &q
	}
	return nil
}

func limitSecrets(known []string, auth *Auth) []string {
	secrets := append([]string{}, known...)
	if auth != nil {
		secrets = append(secrets, auth.secretValues()...)
	}
	return secrets
}

func codexKeyLimit(_ http.Header, body []byte) error {
	var payload struct {
		Error struct {
			Code string `json:"code"`
			Type string `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return nil
	}
	if payload.Error.Type == "insufficient_quota" {
		return &ErrCreditExhausted{Status: http.StatusTooManyRequests}
	}
	switch payload.Error.Code {
	case "credit_balance_exhausted", "organization_spend_limit_exceeded", "project_spend_limit_exceeded", "organization_usage_limit_exceeded":
		return &ErrCreditExhausted{Status: http.StatusTooManyRequests}
	}
	return nil
}

// usage_limit_reached is a usage stop whose windows come from the headers; usage_not_included is a rejection.
func codexAccountLimit(_ http.Header, body []byte) error {
	var payload struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return nil
	}
	switch payload.Error.Type {
	case "usage_limit_reached":
		return &ErrQuotaReached{}
	case "usage_not_included":
		return &ErrProviderRejected{Status: http.StatusTooManyRequests}
	default:
		return nil
	}
}
