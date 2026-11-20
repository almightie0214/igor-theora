package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

var ErrTokenExpired = errors.New("authentication token expired")

func (c *Client) prepareAuth(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if c.auth == nil {
		return false, ErrNotLoggedIn
	}
	sent := c.auth.credentials()
	if sent.key() || c.opts.Now().Add(60*time.Second).Before(sent.expires) {
		return false, nil
	}
	if c.opts.NoRefresh {
		return false, ErrTokenExpired
	}
	return c.auth.refreshIfCurrent(ctx, c, sent)
}

// Same expiry check and single 401 refresh as Complete.
func (c *Client) query(ctx context.Context, endpoint string, limit int64) ([]byte, error) {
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
		if resp.StatusCode == http.StatusUnauthorized && sent.apiKey != "" {
			resp.Body.Close()
			return nil, &ErrProviderRejected{Status: 401, Body: sent.provider + " API key rejected"}
		}
		if resp.StatusCode == http.StatusUnauthorized && c.opts.NoRefresh {
			resp.Body.Close()
			return nil, ErrTokenExpired
		}
		if resp.StatusCode == http.StatusUnauthorized && !refreshed {
			resp.Body.Close()
			refreshed, err = c.auth.refreshIfCurrent(ctx, c, sent)
			if err != nil {
				return nil, err
			}
			continue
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
	for key, value := range c.opts.Headers("") {
		req.Header.Set(key, value)
	}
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
		return nil, &ErrProviderRejected{Status: resp.StatusCode, Body: safeBody(data, secrets...)}
	}
	return data, nil
}

func (c *Client) ModelWindows(ctx context.Context) (map[string]int, error) {
	if c.opts.ModelsURL == "" {
		return nil, errors.New("model list unsupported")
	}
	data, err := c.query(ctx, c.opts.ModelsURL, 64<<10)
	if err != nil {
		return nil, err
	}
	var body struct {
		Data []struct {
			ID             string `json:"id"`
			MaxInputTokens *int   `json:"max_input_tokens"`
			ContextLength  int    `json:"context_length"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &body) != nil || body.Data == nil {
		return nil, errors.New("invalid model list JSON")
	}
	windows := make(map[string]int, len(body.Data))
	for _, model := range body.Data {
		if model.ID == "" {
			continue
		}
		window := model.ContextLength
		if model.MaxInputTokens != nil {
			window = *model.MaxInputTokens
		}
		windows[model.ID] = window
	}
	return windows, nil
}

// A 401 is not refreshed or retried.
func (c *Client) CheckAccess(ctx context.Context) error {
	_, err := c.checkAccess(ctx)
	return err
}

func (c *Client) Organization(ctx context.Context) (string, error) {
	if c.opts.OrganizationHeader == "" || c.opts.ModelsURL == "" {
		return "", errors.New("organization lookup unsupported")
	}
	ctx, cancel := context.WithTimeout(ctx, portalTimeout)
	defer cancel()
	headers, err := c.checkAccess(ctx)
	if err != nil {
		return "", err
	}
	values := headers.Values(c.opts.OrganizationHeader)
	if len(values) == 0 || values[0] == "" {
		return "", errors.New(lang.Text(lang.Current(), "조직 id가 없음"))
	}
	if len(values) != 1 || !validPortalHeader(values[0]) {
		return "", errors.New("invalid organization header")
	}
	return values[0], nil
}

func (c *Client) checkAccess(ctx context.Context) (http.Header, error) {
	if _, err := c.prepareAuth(ctx); err != nil {
		return nil, err
	}
	resp, sent, err := c.get(ctx, c.opts.ModelsURL)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		resp.Body.Close()
		return resp.Header, nil
	}
	data, err := c.readQuery(ctx, resp, sent.secrets, 64<<10)
	if err != nil {
		return nil, authRejection(err, sent)
	}
	return nil, &ErrProviderRejected{Status: resp.StatusCode, Body: safeBody(data, limitSecrets(sent.secrets, c.auth)...)}
}
