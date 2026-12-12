package codex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// WithVersion resolves the version before a group of concurrent requests starts.
func (c Client) WithVersion(ctx context.Context) (*Client, error) {
	if err := c.prepareVersion(ctx); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Client) prepareVersion(ctx context.Context) error {
	if c.source == nil || c.version != "" {
		return nil
	}
	var err error
	c.version, err = c.source.load(ctx, c.http, false)
	return err
}

func (c *Client) prepareAuth(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := c.prepareVersion(ctx); err != nil {
		return false, err
	}
	sent := c.auth.credentials()
	if sent.key() || time.Now().Add(60*time.Second).Before(sent.expires) {
		return false, nil
	}
	return c.auth.refreshIfCurrent(ctx, c, sent)
}

// Same expiry check and single 401 refresh as Complete.
func (c Client) query(ctx context.Context, endpoint, model string, limit int64) ([]byte, error) {
	refreshed, err := c.prepareAuth(ctx)
	if err != nil {
		return nil, err
	}
	var known []string
	for {
		resp, sent, err := c.get(ctx, endpoint)
		known = append(known, sent.secrets...)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusUnauthorized && !sent.key() && !refreshed {
			resp.Body.Close()
			refreshed, err = c.auth.refreshIfCurrent(ctx, &c, sent)
			if err != nil {
				return nil, err
			}
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			err := c.quotaLimit(ctx, resp, nil, known, c.headerQuota(resp, nil, model))
			resp.Body.Close()
			if err == nil {
				err = &ErrQuotaReached{Body: "provider query rate limited"}
			}
			return nil, authRejection(err, sent)
		}
		data, err := c.readQuery(ctx, resp, known, limit)
		return data, authRejection(err, sent)
	}
}

func (c *Client) get(ctx context.Context, endpoint string) (*http.Response, authValues, error) {
	sent := c.auth.credentials()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sent.endpoint(endpoint, ""), nil)
	if err != nil {
		return nil, authValues{}, errors.New("invalid provider query endpoint")
	}
	c.setHeaders(req, "")
	req.Header.Set("Accept", "application/json")
	resp, err := c.authorized(ctx, req, &sent)
	if err != nil {
		var rejected *ErrProviderRejected
		if errors.As(err, &rejected) {
			return nil, sent, authRejection(err, sent)
		}
		if ctx.Err() != nil {
			return nil, sent, ctx.Err()
		}
		return nil, sent, fmt.Errorf("provider query: %w", ErrProviderUnavailable)
	}
	return resp, sent, nil
}

func (c *Client) readQuery(ctx context.Context, resp *http.Response, secrets []string, limit int64) ([]byte, error) {
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("read provider query: %w", ErrProviderUnavailable)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		secrets = append(secrets, c.auth.secretValues()...)
		return nil, c.rejection(resp.StatusCode, data, secrets)
	}
	return data, nil
}
