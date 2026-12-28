package codex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

func (c *Client) prepareVersion(ctx context.Context) error {
	if !IsSubscription(c.auth.Provider) || c.version != "" {
		return nil
	}
	var err error
	c.version, err = subscriptions[c.auth.Provider].version.load(ctx, c.http, false)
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
	if !IsSubscription(sent.provider) || time.Now().Add(60*time.Second).Before(sent.expires) {
		return false, nil
	}
	return c.auth.refreshIfCurrent(ctx, c, sent)
}

// Same expiry check and single 401 refresh as Complete.
func (c Client) query(ctx context.Context, endpoint, model string, limit int64) ([]byte, error) {
	data, _, err := c.queryHeader(ctx, endpoint, model, limit)
	return data, err
}

// AccountHeader reads the value the provider puts in a response header to name the account the credential belongs to.
func (c Client) AccountHeader(ctx context.Context, name string) (string, error) {
	_, header, err := c.queryHeader(ctx, c.opts.ModelsURL, "", 4<<20)
	if err != nil {
		return "", err
	}
	return header.Get(name), nil
}

func (c Client) queryHeader(ctx context.Context, endpoint, model string, limit int64) ([]byte, http.Header, error) {
	refreshed, err := c.prepareAuth(ctx)
	if err != nil {
		return nil, nil, err
	}
	var known []string
	for {
		resp, sent, err := c.get(ctx, endpoint)
		known = append(known, sent.secrets...)
		if err != nil {
			return nil, nil, err
		}
		if resp.StatusCode == http.StatusUnauthorized && IsSubscription(sent.provider) && !refreshed {
			resp.Body.Close()
			refreshed, err = c.auth.refreshIfCurrent(ctx, &c, sent)
			if err != nil {
				return nil, nil, err
			}
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			err := c.quotaLimit(ctx, resp, nil, known, c.headerQuota(resp, nil, model))
			resp.Body.Close()
			if err == nil {
				err = &ErrQuotaReached{Body: "provider query rate limited"}
			}
			return nil, nil, authRejection(err, sent)
		}
		data, err := c.readQuery(ctx, resp, known, limit)
		return data, resp.Header, authRejection(err, sent)
	}
}

func (c *Client) get(ctx context.Context, endpoint string) (*http.Response, authValues, error) {
	sent := c.auth.credentials()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sent.endpoint(endpoint, ""), nil)
	if err != nil {
		return nil, authValues{}, lang.Errorf("invalid provider query endpoint")
	}
	c.setHeaders(req, "")
	req.Header.Set("Accept", "application/json")
	resp, err := c.authorized(ctx, req, &sent)
	if err != nil {
		if _, ok := errors.AsType[*ErrProviderRejected](err); ok {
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
