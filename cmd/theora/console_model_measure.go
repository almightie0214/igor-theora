package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

func consoleModelMeasureWriteRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/settings/models/measure", true, false, consoleRouteBody{media: "application/json", limit: 64 * 1024}, func(c *consoleControl, ctx context.Context, _ string, data []byte, _ consoleTarget) (consoleRow, int, error) {
		return c.measureModel(ctx, data)
	})}
}

func (c *consoleControl) measureModel(ctx context.Context, data []byte) (consoleRow, int, error) {
	language := lang.Current()
	var input struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Window   bool   `json:"window"`
		Efforts  bool   `json:"efforts"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	if input.Provider == "" || input.Model == "" {
		return nil, 400, errors.New("provider and model are required")
	}
	if !input.Window && !input.Efforts {
		return nil, 400, errors.New("window or efforts must be measured")
	}
	if !containsAccount(accountProviders, input.Provider) {
		return nil, 400, errors.New(input.Provider + lang.Text(language, "은 아는 provider가 아니다"))
	}
	auth, _, err := consoleModelAuth(c.home, input.Provider)
	if err != nil {
		return nil, 400, errors.New(lang.Text(language, "연결된 계정이 없다"))
	}
	// A queued request ends with its caller, not with the measurement it waits on.
	gate := c.measureSlot()
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	default:
		// The test seam reports this wait so serialization is a signal, not a timeout.
		if c.measureQueued != nil {
			c.measureQueued()
		}
		select {
		case gate <- struct{}{}:
			defer func() { <-gate }()
		case <-ctx.Done():
			return nil, 400, ctx.Err()
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	client := codex.NewClient(auth, c.measurePreset(input.Provider, auth))
	return measureParts(ctx, client, input.Model, input.Window, input.Efforts), 200, nil
}

// Console reads never refresh a token; the engine owns refresh (§1.2·§8.1·§18.9).
func (c *consoleControl) measurePreset(provider string, auth *codex.Auth) codex.Options {
	opts := c.providerPreset(provider, auth)
	opts.NoRefresh = true
	return opts
}

// Parts are measured apart so a failed window still returns the strengths.
func measureParts(ctx context.Context, client *codex.Client, model string, window, efforts bool) consoleRow {
	row := consoleRow{}
	if window {
		tokens, err := client.MeasureWindow(ctx, model)
		row["context_tokens"] = tokens
		row["window_error"] = measureErrorText(err)
	}
	if efforts {
		levels, err := client.MeasureEfforts(ctx, model)
		row["reasoning_efforts"] = levels
		row["efforts_error"] = measureErrorText(err)
	}
	return row
}

func measureErrorText(err error) string {
	if err == nil {
		return ""
	}
	return strings.Join(strings.Fields(err.Error()), " ")
}

func (c *consoleControl) measureSlot() chan struct{} {
	c.measureMu.Lock()
	defer c.measureMu.Unlock()
	if c.measureGate == nil {
		c.measureGate = make(chan struct{}, 1)
	}
	return c.measureGate
}
