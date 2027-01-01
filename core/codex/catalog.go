package codex

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Model holds catalog metadata. A nil list means the provider did not report it.
type Model struct {
	Window         int
	ProviderWindow int
	// Efforts are the catalog's levels, or the supported measured levels when the catalog reports none.
	Efforts []string
	// MeasuredEfforts is non-nil only when the catalog reports no efforts and Theora has measured some.
	MeasuredEfforts []MeasuredEffort
	ServiceTiers    []string
	// Window is the effective size read from storage; ProviderWindow is the original size.
	Configured bool
	ManualOnly bool // The model has an override but was absent from the provider catalog.
	// Line is the family the provider says the model is of, Released when it came out in Unix seconds, and Rank its place
	// among those the provider recommends, 1 first. Each is empty where the list does not say.
	Line     string
	Released int64
	Rank     int
	// Hidden marks a model that the provider's own apps leave out, or that no new person may use.
	Hidden bool
}

// MeasuredEffort is the outcome of a request sent to the model with one effort level.
type MeasuredEffort struct {
	Effort    string `json:"effort"`
	Supported bool   `json:"supported"`
}

type listedModel struct {
	MaxPrompt       int      `json:"max_prompt_length"`
	Aliases         []string `json:"aliases"`
	ID              string   `json:"id"`
	Slug            string   `json:"slug"`
	Name            string   `json:"name"`
	MaxContext      int      `json:"max_context_window"`
	MaxInput        int      `json:"max_input_tokens"`
	ContextLength   int      `json:"context_length"`
	InputLimit      int      `json:"inputTokenLimit"`
	Window          int      `json:"context_window"`
	ReasoningLevels []struct {
		Effort string `json:"effort"`
	} `json:"supported_reasoning_levels"`
	Tiers []struct {
		ID string `json:"id"`
	} `json:"service_tiers"`
	Capabilities struct {
		Effort    *effortLevels `json:"effort"`
		Reasoning any           `json:"reasoning_effort"`
	} `json:"capabilities"`
	// Lists that share these names do not agree on what is in them, so another kind of value counts as none.
	Line       any `json:"line"`
	Lifecycle  any `json:"lifecycle"`
	Visibility any `json:"visibility"`
	Priority   any `json:"priority"`
	Created    any `json:"created"`
	CreatedAt  any `json:"created_at"`
	WordPrice  any `json:"completion_text_token_price"`
}

// released reads when a model came out. The epoch stands for a date nobody knows.
func (m listedModel) released() int64 {
	for _, v := range []any{m.Created, m.CreatedAt} {
		switch v := v.(type) {
		case float64:
			return max(0, int64(v))
		case string:
			if at, err := time.Parse(time.RFC3339, v); err == nil {
				return max(0, at.Unix())
			}
		}
	}
	return 0
}

type effortLevels []string

// Read the object's keys in provider order, including when "supported" comes last.
func (levels *effortLevels) UnmarshalJSON(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return lang.Errorf("invalid effort capability")
	}
	*levels = effortLevels{}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return err
		}
		if key == "supported" {
			var enabled bool
			if err := d.Decode(&enabled); err != nil {
				return err
			}
			if !enabled {
				*levels = effortLevels{}
				return nil
			}
			continue
		}
		var level struct {
			Supported bool `json:"supported"`
		}
		if err := d.Decode(&level); err != nil {
			return err
		}
		if level.Supported {
			*levels = append(*levels, key.(string))
		}
	}
	return nil
}

// efforts are the levels of a model, in whichever of the three ways its list tells them.
func (m listedModel) efforts() (efforts []string) {
	if m.ReasoningLevels != nil {
		efforts = make([]string, 0, len(m.ReasoningLevels))
		for _, level := range m.ReasoningLevels {
			if level.Effort != "" {
				efforts = append(efforts, level.Effort)
			}
		}
	} else if m.Capabilities.Effort != nil {
		efforts = *m.Capabilities.Effort
	} else if levels, ok := m.Capabilities.Reasoning.([]any); ok {
		for _, level := range levels {
			if effort, _ := level.(string); effort != "" {
				efforts = append(efforts, effort)
			}
		}
	}
	return efforts
}

func (m listedModel) metadata() Model {
	info := Model{ProviderWindow: cmp.Or(m.MaxInput, m.MaxContext, m.Window, m.ContextLength, m.InputLimit, m.MaxPrompt), Released: m.released()}
	info.Line, _ = m.Line.(string)
	if rank, ok := m.Priority.(float64); ok && rank > 0 {
		info.Rank = int(rank)
	}
	info.Hidden = m.Visibility == "hide" || m.Visibility == "none" || m.Lifecycle == "deprecated" || m.Lifecycle == "retired"
	info.Efforts = m.efforts()
	if m.Tiers != nil {
		info.ServiceTiers = make([]string, 0, len(m.Tiers))
		for _, tier := range m.Tiers {
			if tier.ID != "" {
				info.ServiceTiers = append(info.ServiceTiers, tier.ID)
			}
		}
	}
	return info
}

type modelPage struct {
	Data            []listedModel `json:"data"`
	Models          []listedModel `json:"models"`
	PublisherModels []listedModel `json:"publisherModels"`
	Next            string        `json:"nextPageToken"`
	HasMore         bool          `json:"has_more"`
	LastID          string        `json:"last_id"`
}

// collect adds the models of a page. writers: the list prices the words that a model writes, and has models of pictures too.
func (page modelPage) collect(models map[string]Model, writers bool) {
	for _, entries := range [][]listedModel{page.Data, page.Models, page.PublisherModels} {
		for _, m := range entries {
			if writers && m.WordPrice == nil {
				continue
			}
			id := cmp.Or(m.ID, m.Slug)
			if id == "" && m.Name != "" {
				id = path.Base(m.Name)
			}
			info := m.metadata()
			if id == "" {
				continue
			}
			models[id] = info
			for _, alias := range m.Aliases {
				if alias != "" {
					models[alias] = info
				}
			}
		}
	}
}

func (c Client) Models(ctx context.Context, model string, refresh *sync.Once) (map[string]Model, error) {
	endpoint, err := url.Parse(c.opts.ModelsURL)
	if err != nil {
		return nil, err
	}
	if profile, ok := subscriptions[c.auth.Provider]; ok {
		var force bool
		if refresh != nil {
			refresh.Do(func() { force = true })
		}
		c.version, err = profile.version.load(ctx, c.http, force)
		if err != nil {
			return nil, err
		}
	}
	if c.auth.Provider == "codex" {
		query := endpoint.Query()
		query.Set("client_version", c.version)
		endpoint.RawQuery = query.Encode()
	}
	return c.listModels(ctx, endpoint, model)
}

func (c *Client) listModels(ctx context.Context, endpoint *url.URL, model string) (map[string]Model, error) {
	models := make(map[string]Model)
	seen := make(map[string]bool)
	for {
		address := endpoint.String()
		if seen[address] {
			return nil, errors.New("repeated model catalog page")
		}
		seen[address] = true
		const limit = 1 << 20
		data, err := c.query(ctx, address, model, limit+1)
		if err != nil {
			return nil, err
		}
		var page modelPage
		if len(data) > limit || json.Unmarshal(data, &page) != nil || (page.Data == nil && page.Models == nil && page.PublisherModels == nil) {
			return nil, errors.New("invalid model catalog page")
		}
		page.collect(models, c.auth.Provider == "xai")
		query := endpoint.Query()
		switch {
		case page.Next != "":
			query.Set("pageToken", page.Next)
		case page.HasMore && page.LastID != "":
			query.Set("after_id", page.LastID)
		case page.HasMore:
			return nil, errors.New("model catalog missing pagination cursor")
		default:
			return models, nil
		}
		endpoint.RawQuery = query.Encode()
	}
}
