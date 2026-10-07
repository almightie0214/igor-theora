package codex

import (
	"context"
	"encoding/json"
	"fmt"
)

const defaultCatalogURL = "https://chatgpt.com/backend-api/codex/models?client_version=0.159.0"

// Catalog reads Codex model maximum context windows using current credentials.
func (c *Client) Catalog(ctx context.Context) (map[string]int, error) {
	endpoint := c.opts.CatalogURL
	if endpoint == "" {
		endpoint = defaultCatalogURL
	}
	data, err := c.query(ctx, endpoint, 1<<20)
	if err != nil {
		return nil, err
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
