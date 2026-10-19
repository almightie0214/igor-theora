package codex

import (
	"context"
	"encoding/json"
	"fmt"
)

const defaultCatalogURL = "https://chatgpt.com/backend-api/codex/models?client_version=0.159.0"

// ServiceTier retains the provider's actual tier ID and public display metadata.
type ServiceTier struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ModelCapabilities uses nil for unconfirmed metadata and an empty slice for a
// confirmed empty list. It is display metadata, not request validation.
type ModelCapabilities struct {
	ReasoningEfforts []string      `json:"reasoning_efforts"`
	ServiceTiers     []ServiceTier `json:"service_tiers"`
}

type CatalogModel struct {
	ContextTokens int
	ModelCapabilities
}

type catalogEntry struct {
	Slug             string          `json:"slug"`
	ID               string          `json:"id"`
	MaxContextWindow int             `json:"max_context_window"`
	MaxInputTokens   *int            `json:"max_input_tokens"`
	ContextLength    int             `json:"context_length"`
	ReasoningLevels  json.RawMessage `json:"supported_reasoning_levels"`
	ServiceTiers     json.RawMessage `json:"service_tiers"`
	Capabilities     json.RawMessage `json:"capabilities"`
	Reasoning        json.RawMessage `json:"reasoning"`
}

// Catalog reads Codex model maximum context windows using current credentials.
func (c *Client) Catalog(ctx context.Context) (map[string]int, error) {
	models, err := c.CatalogModels(ctx)
	if err != nil {
		return nil, err
	}
	windows := make(map[string]int)
	for id, model := range models {
		if model.ContextTokens > 0 {
			windows[id] = model.ContextTokens
		}
	}
	return windows, nil
}

// CatalogModels reads windows and capabilities in one Codex catalog request.
func (c *Client) CatalogModels(ctx context.Context) (map[string]CatalogModel, error) {
	endpoint := c.opts.CatalogURL
	if endpoint == "" {
		endpoint = defaultCatalogURL
	}
	data, err := c.query(ctx, endpoint, 1<<20)
	if err != nil {
		return nil, err
	}
	var catalog struct {
		Models []catalogEntry `json:"models"`
	}
	if json.Unmarshal(data, &catalog) != nil {
		return nil, fmt.Errorf("invalid catalog JSON")
	}
	models := make(map[string]CatalogModel)
	for _, entry := range catalog.Models {
		window := entry.MaxContextWindow
		if window <= 0 {
			window = models[entry.Slug].ContextTokens
		}
		models[entry.Slug] = CatalogModel{window, entry.capabilities()}
	}
	return models, nil
}

// ListedModels reads the current connection's public model metadata.
// Missing capability fields stay unknown; model names never imply support.
func (c *Client) ListedModels(ctx context.Context) (map[string]CatalogModel, error) {
	if c.opts.ModelsURL == "" {
		return nil, fmt.Errorf("model list unsupported")
	}
	data, err := c.query(ctx, c.opts.ModelsURL, 64<<10)
	if err != nil {
		return nil, err
	}
	var body struct {
		Data []catalogEntry `json:"data"`
	}
	if json.Unmarshal(data, &body) != nil || body.Data == nil {
		return nil, fmt.Errorf("invalid model list JSON")
	}
	models := make(map[string]CatalogModel)
	for _, entry := range body.Data {
		if entry.ID == "" {
			continue
		}
		window := entry.ContextLength
		if entry.MaxInputTokens != nil {
			window = *entry.MaxInputTokens
		}
		models[entry.ID] = CatalogModel{window, entry.capabilities()}
	}
	return models, nil
}

func (e catalogEntry) reasoningEfforts() map[string]bool {
	if len(e.ReasoningLevels) == 0 {
		if len(e.Capabilities) != 0 {
			return listedEfforts(e.Capabilities)
		}
		var reasoning struct {
			Efforts json.RawMessage `json:"supported_efforts"`
			Disable json.RawMessage `json:"disable"`
		}
		if json.Unmarshal(e.Reasoning, &reasoning) != nil {
			return nil
		}
		found := arrayEfforts(reasoning.Efforts)
		if found != nil && len(reasoning.Disable) != 0 && string(reasoning.Disable) != "null" {
			found["none"] = true
		}
		return found
	}
	var levels []struct {
		Effort string `json:"effort"`
	}
	if json.Unmarshal(e.ReasoningLevels, &levels) != nil || levels == nil {
		return nil
	}
	found := map[string]bool{}
	for _, level := range levels {
		found[level.Effort] = true
	}
	return found
}

func listedEfforts(raw json.RawMessage) map[string]bool {
	var caps map[string]json.RawMessage
	if json.Unmarshal(raw, &caps) != nil {
		return nil
	}
	if raw, ok := caps["reasoning_effort"]; ok {
		return arrayEfforts(raw)
	}
	return claudeEfforts(caps["effort"])
}

func arrayEfforts(raw json.RawMessage) map[string]bool {
	var levels []*string
	if json.Unmarshal(raw, &levels) != nil || levels == nil {
		return nil
	}
	found := map[string]bool{}
	for _, level := range levels {
		if level == nil {
			return nil
		}
		found[*level] = true
	}
	return found
}

func claudeEfforts(raw json.RawMessage) map[string]bool {
	var effort map[string]json.RawMessage
	if json.Unmarshal(raw, &effort) != nil || effort == nil {
		return nil
	}
	var supported *bool
	if json.Unmarshal(effort["supported"], &supported) != nil || supported == nil {
		return nil
	}
	found := map[string]bool{}
	if !*supported {
		return found
	}
	delete(effort, "supported")
	for name, raw := range effort {
		var level struct {
			Supported *bool `json:"supported"`
		}
		if json.Unmarshal(raw, &level) != nil || level.Supported == nil {
			return nil
		}
		found[name] = *level.Supported
	}
	return found
}

func (e catalogEntry) capabilities() ModelCapabilities {
	caps := ModelCapabilities{}
	levels := e.reasoningEfforts()
	if levels != nil {
		caps.ReasoningEfforts = []string{}
		for _, effort := range []string{"none", "low", "medium", "high", "xhigh", "max"} {
			if levels[effort] {
				caps.ReasoningEfforts = append(caps.ReasoningEfforts, effort)
			}
		}
	}
	var tiers []ServiceTier
	if json.Unmarshal(e.ServiceTiers, &tiers) == nil && tiers != nil {
		caps.ServiceTiers = []ServiceTier{}
		seen := map[string]bool{}
		for _, tier := range tiers {
			if tier.ID != "" && !seen[tier.ID] {
				caps.ServiceTiers = append(caps.ServiceTiers, tier)
				seen[tier.ID] = true
			}
		}
	}
	return caps
}
