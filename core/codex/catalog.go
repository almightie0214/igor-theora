package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path"
)

type listedModel struct {
	MaxPrompt     int      `json:"max_prompt_length"`
	Aliases       []string `json:"aliases"`
	ID            string   `json:"id"`
	Slug          string   `json:"slug"`
	Name          string   `json:"name"`
	MaxContext    int      `json:"max_context_window"`
	MaxInput      int      `json:"max_input_tokens"`
	ContextLength int      `json:"context_length"`
	InputLimit    int      `json:"inputTokenLimit"`
	Window        int      `json:"context_window"`
}

type modelPage struct {
	Data            []listedModel `json:"data"`
	Models          []listedModel `json:"models"`
	PublisherModels []listedModel `json:"publisherModels"`
	Next            string        `json:"nextPageToken"`
	HasMore         bool          `json:"has_more"`
	LastID          string        `json:"last_id"`
}

func (page modelPage) collect(windows map[string]int) {
	for _, entries := range [][]listedModel{page.Data, page.Models, page.PublisherModels} {
		for _, m := range entries {
			id := cmp.Or(m.ID, m.Slug)
			if id == "" && m.Name != "" {
				id = path.Base(m.Name)
			}
			size := cmp.Or(m.MaxInput, m.MaxContext, m.Window, m.ContextLength, m.InputLimit, m.MaxPrompt)
			if size <= 0 || id == "" {
				continue
			}
			windows[id] = size
			for _, alias := range m.Aliases {
				if alias != "" {
					windows[alias] = size
				}
			}
		}
	}
}

func (c *Client) ModelWindows(ctx context.Context, model string) (map[string]int, error) {
	endpoint, err := url.Parse(c.opts.ModelsURL)
	if err != nil {
		return nil, err
	}
	windows := make(map[string]int)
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
		page.collect(windows)
		query := endpoint.Query()
		switch {
		case page.Next != "":
			query.Set("pageToken", page.Next)
		case page.HasMore && page.LastID != "":
			query.Set("after_id", page.LastID)
		case page.HasMore:
			return nil, errors.New("model catalog missing pagination cursor")
		default:
			return windows, nil
		}
		endpoint.RawQuery = query.Encode()
	}
}
