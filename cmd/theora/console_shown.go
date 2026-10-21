package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

// measureModelWindow asks the provider for one model's largest accepted
// max_tokens. It writes nothing; the screen saves the number through the usual
// models save. Only one measurement runs at a time and each has a 2 minute cap.
func (c *consoleControl) measureModelWindow(ctx context.Context, data []byte) (consoleRow, int, error) {
	var input struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.Provider == "" || input.Model == "" {
		return nil, 400, errors.New("provider and model are required")
	}
	if !containsAccount(accountProviders, input.Provider) || c.providerPreset(input.Provider, nil).WindowOverflow == nil {
		return nil, 400, errors.New(input.Provider + " 모델의 창은 측정하지 않는다")
	}
	auth, _, err := consoleModelAuth(c.project, input.Provider)
	if err != nil {
		return nil, 400, err
	}
	// A request queued behind the running measurement ends with its own request.
	gate := c.measureSlot()
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	case <-ctx.Done():
		return nil, 400, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	tokens, err := codex.NewClient(auth, c.providerPreset(input.Provider, auth)).MeasureWindow(ctx, input.Model)
	if err != nil {
		return nil, 400, err
	}
	return consoleRow{"context_tokens": tokens}, 200, nil
}

// measureSlot is the one measurement slot. A caller that waits for it observes
// its own context, so a cancelled request returns instead of waiting for the
// running measurement.
func (c *consoleControl) measureSlot() chan struct{} {
	c.measureMu.Lock()
	defer c.measureMu.Unlock()
	if c.measureGate == nil {
		c.measureGate = make(chan struct{}, 1)
	}
	return c.measureGate
}

func (c *consoleControl) shownModels(data []byte) (consoleRow, int, error) {
	var input struct {
		Revision string `json:"revision"`
		config.Models
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	revision, err := config.SaveShownModels(filepath.Join(c.project, ".theora", "config", "theora.json"), input.Models, input.Revision)
	code := 200
	if err != nil {
		code = 400
	}
	if errors.Is(err, config.ErrConfigChanged) {
		code = 409
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		code = 500
	}
	return consoleRow{"revision": revision}, code, err
}

// Saved choices never depend on a live provider catalog or on configured roles.
func consoleSavedModels(models config.Models) map[string][]consoleModelItem {
	choices := map[string][]consoleModelItem{}
	for _, provider := range accountProviders {
		choices[provider] = []consoleModelItem{}
	}
	for _, key := range models.Shown {
		provider, id, _ := strings.Cut(key, ":")
		caps := models.Capabilities[key]
		tiers := []codex.ServiceTier(nil)
		if caps.ServiceTiers != nil {
			tiers = []codex.ServiceTier{}
		}
		for _, tier := range caps.ServiceTiers {
			tiers = append(tiers, codex.ServiceTier{ID: tier.ID, Name: tier.Name, Description: tier.Description})
		}
		choices[provider] = append(choices[provider], consoleModelItem{ID: id, Listed: true, ContextTokens: caps.ContextTokens, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: caps.ReasoningEfforts, ServiceTiers: tiers}})
	}
	return choices
}

func consoleSavedCatalog(models config.Models, provider string) map[string]int {
	windows := map[string]int{}
	for _, key := range models.Shown {
		p, id, _ := strings.Cut(key, ":")
		if p == provider {
			windows[id] = models.Capabilities[key].ContextTokens
		}
	}
	return windows
}
