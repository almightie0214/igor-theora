package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const defaultCatalogURL = "https://chatgpt.com/backend-api/codex/models?client_version=0.159.0"

// Catalog reads Codex model maximum context windows using the current credentials.
// It refreshes expiring credentials before GET, without catalog retries or backoff.
// Options.CatalogURL overrides the endpoint for tests, independently of Options.URL.
func (c *Client) Catalog(ctx context.Context) (map[string]int, error) {
	if c.auth == nil {
		return nil, ErrNotLoggedIn
	}
	_, _, expires, _ := c.auth.credentials()
	if !c.opts.Now().Add(60 * time.Second).Before(expires) {
		if err := c.auth.Refresh(ctx, c); err != nil {
			return nil, err
		}
	}
	endpoint := c.opts.CatalogURL
	if endpoint == "" {
		endpoint = defaultCatalogURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid catalog endpoint")
	}
	access, account, _, secrets := c.auth.credentials()
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("ChatGPT-Account-ID", account)
	req.Header.Set("Originator", "codex_cli_rs")
	req.Header.Set("User-Agent", "codex_cli_rs")
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("catalog request failed")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("read catalog response failed")
	}
	if resp.StatusCode != http.StatusOK {
		secrets = append(secrets, c.auth.secretValues()...)
		return nil, fmt.Errorf("catalog HTTP %d: %s", resp.StatusCode, safeBody(data, secrets...))
	}
	var catalog struct {
		Models []struct {
			Slug             string `json:"slug"`
			MaxContextWindow int    `json:"max_context_window"`
		} `json:"models"`
	}
	if json.Unmarshal(data, &catalog) != nil {
		return nil, fmt.Errorf("invalid catalog JSON")
	}
	windows := make(map[string]int)
	for _, model := range catalog.Models {
		if model.MaxContextWindow > 0 {
			windows[model.Slug] = model.MaxContextWindow
		}
	}
	return windows, nil
}
