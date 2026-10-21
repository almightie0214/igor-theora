package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// measureModel asks the provider for the requested parts of one model, its
// window and its accepted strengths, and writes nothing. Only one measurement
// runs at a time, each has a 2 minute cap, and a cancelled request stops its
// measurement.
func (c *consoleControl) measureModel(ctx context.Context, data []byte) (consoleRow, int, error) {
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
		return nil, 400, errors.New(input.Provider + "은 아는 provider가 아니다")
	}
	auth, _, err := consoleModelAuth(c.project, input.Provider)
	if err != nil {
		return nil, 400, errors.New("연결된 계정이 없다")
	}
	// A request queued behind the running measurement ends with its own request.
	gate := c.measureSlot()
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	default:
		// The slot is taken, so this request waits for it; the test seam reports
		// that wait, which makes the serialization check a positive signal.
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

// measurePreset is the measurement preset. Like every other console read it
// never refreshes a token: the engine owns refresh (§1.2·§8.1·§18.9), so an
// expired token ends the measurement with an error.
func (c *consoleControl) measurePreset(provider string, auth *codex.Auth) codex.Options {
	opts := c.providerPreset(provider, auth)
	opts.NoRefresh = true
	return opts
}

// measureParts measures the requested parts separately, so a failed window
// still returns the strengths and each error keeps its own field.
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

// measureErrorText is the stripped error message, or "" for success.
func measureErrorText(err error) string {
	if err == nil {
		return ""
	}
	return strings.Join(strings.Fields(err.Error()), " ")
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
