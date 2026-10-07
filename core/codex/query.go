package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

var ErrTokenExpired = errors.New("authentication token expired")

func (c *Client) prepareAuth(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if c.auth == nil {
		return false, ErrNotLoggedIn
	}
	access, _, expires, _ := c.auth.credentials()
	if c.opts.Now().Add(60 * time.Second).Before(expires) {
		return false, nil
	}
	if c.opts.NoRefresh {
		return false, ErrTokenExpired
	}
	return true, c.auth.refreshIfCurrent(ctx, c, access)
}

// query uses the same expiry and single 401 refresh rules as Complete.
func (c *Client) query(ctx context.Context, endpoint string, limit int64) ([]byte, error) {
	refreshed, err := c.prepareAuth(ctx)
	if err != nil {
		return nil, err
	}
	var known []string
	for {
		resp, secrets, err := c.get(ctx, endpoint)
		known = append(known, secrets...)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusUnauthorized && c.opts.NoRefresh {
			resp.Body.Close()
			return nil, ErrTokenExpired
		}
		if resp.StatusCode == http.StatusUnauthorized && !refreshed {
			resp.Body.Close()
			refreshed = true
			if err := c.auth.refreshIfCurrent(ctx, c, secrets[0]); err != nil {
				return nil, err
			}
			continue
		}
		return c.readQuery(ctx, resp, known, limit)
	}
}

func (c *Client) get(ctx context.Context, endpoint string) (*http.Response, []string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, nil, errors.New("invalid provider query endpoint")
	}
	access, _, _, secrets := c.auth.credentials()
	for key, value := range c.opts.Headers("") {
		req.Header.Set(key, value)
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, fmt.Errorf("provider query: %w", ErrProviderUnavailable)
	}
	return resp, secrets, nil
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
		return nil, &ErrProviderRejected{Status: resp.StatusCode, Body: safeBody(data, secrets...)}
	}
	return data, nil
}

func (c *Client) ModelIDs(ctx context.Context) ([]string, error) {
	if c.opts.ModelsURL == "" {
		return nil, errors.New("model list unsupported")
	}
	data, err := c.query(ctx, c.opts.ModelsURL, 64<<10)
	if err != nil {
		return nil, err
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &body) != nil || body.Data == nil {
		return nil, errors.New("invalid model list JSON")
	}
	ids := make([]string, 0, len(body.Data))
	for _, model := range body.Data {
		if model.ID != "" {
			ids = append(ids, model.ID)
		}
	}
	return ids, nil
}
