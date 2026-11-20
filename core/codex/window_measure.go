package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	measurePrompt  = "hi"
	measureCeiling = 4194304 // §8.3 search ceiling
	measureBodyCap = 64 << 10
)

// §8.3; ultra is excluded even when a provider advertises it.
var measureEfforts = []string{"low", "medium", "high", "xhigh", "max"}

type probeOutcome int

const (
	probeFailed probeOutcome = iota
	probeAccepted
	probeOverflow
	probeRefused
)

// Uses the preset encoder and decoder, so there is no second protocol path.
// Never retries: cancellation, a network failure, an unreadable stream, or a failed stream is a failure, not a window or a strength.
func (c *Client) Probe(ctx context.Context, model, prompt string, maxOutput int, effort string) (Response, probeOutcome, error) {
	if _, err := c.prepareAuth(ctx); err != nil {
		return Response{}, probeFailed, err
	}
	body, err := c.opts.Encode(Request{Model: model, Effort: effort, MaxOutputTokens: maxOutput,
		Items: []Item{{Kind: "message", Role: "user", Text: prompt}}})
	if err != nil {
		return Response{}, probeFailed, fmt.Errorf("encode measured request: %w", err)
	}
	resp, sent, err := c.send(ctx, "", model, body)
	if err != nil {
		if ctx.Err() != nil {
			return Response{}, probeFailed, ctx.Err()
		}
		var rejected *ErrProviderRejected
		if errors.As(err, &rejected) {
			return Response{}, probeFailed, err
		}
		return Response{}, probeFailed, fmt.Errorf("measured request: %w", ErrProviderUnavailable)
	}
	if resp.StatusCode == http.StatusOK {
		result, err := c.readResponse(ctx, resp, sent.secrets, nil)
		if err != nil {
			if ctx.Err() != nil {
				return Response{}, probeFailed, ctx.Err()
			}
			return Response{}, probeFailed, err
		}
		if result.Status != "completed" && result.Status != "incomplete" {
			return Response{}, probeFailed, fmt.Errorf("measured request ended %q: %w", result.Status, ErrProviderUnavailable)
		}
		return result, probeAccepted, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, measureBodyCap))
	resp.Body.Close()
	if ctx.Err() != nil {
		return Response{}, probeFailed, ctx.Err()
	}
	if err != nil {
		return Response{}, probeFailed, fmt.Errorf("measured rejection: %w", ErrProviderUnavailable)
	}
	if resp.StatusCode == http.StatusBadRequest {
		if overflowMessage(providerMessage(raw)) {
			return Response{}, probeOverflow, nil
		}
		return Response{}, probeRefused, nil
	}
	// A 401, 405, 429, or 500 never becomes a window or a strength; the rejection keeps its redacted body.
	return Response{}, probeFailed, fmt.Errorf("measured request: %w: %w",
		c.rejection(resp.StatusCode, raw, limitSecrets(sent.secrets, c.auth)), ErrProviderUnavailable)
}

// The wording is provider-independent, so one function classifies every preset.
func overflowMessage(message string) bool {
	lower := strings.ToLower(message)
	for _, wording := range []string{"context length", "context window", "maximum context", "reduce the length"} {
		if strings.Contains(lower, wording) {
			return true
		}
	}
	return false
}

// Only message fields count, so the same wording in a diagnostic field is not an overflow.
func providerMessage(body []byte) string {
	var payload struct {
		Message json.RawMessage `json:"message"`
		Error   struct {
			Message json.RawMessage `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return ""
	}
	for _, field := range []json.RawMessage{payload.Error.Message, payload.Message} {
		if text := messageText(field); text != "" {
			return text
		}
	}
	return ""
}

func messageText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var object struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &object)
	return object.Message
}

// The binary search stays within 25 requests (§8.3).
func (c *Client) MeasureWindow(ctx context.Context, model string) (int, error) {
	short, outcome, err := c.Probe(ctx, model, measurePrompt, 1, "")
	if outcome != probeAccepted {
		return 0, measureError("window", "one output token", outcome, err)
	}
	if _, outcome, err := c.Probe(ctx, model, measurePrompt, measureCeiling, ""); outcome != probeOverflow {
		return 0, measureError("window", "the largest output limit", outcome, err)
	}
	lo, hi := 1, measureCeiling
	for hi-lo > 1 {
		middle := lo + (hi-lo)/2
		_, outcome, err := c.Probe(ctx, model, measurePrompt, middle, "")
		switch outcome {
		case probeAccepted:
			lo = middle
		case probeOverflow:
			hi = middle
		default:
			return 0, measureError("window", "a middle output limit", outcome, err)
		}
	}
	return short.Usage.Input + lo, nil
}

// One failure ends the measurement, so a temporary outage cannot shorten the list.
func (c *Client) MeasureEfforts(ctx context.Context, model string) ([]string, error) {
	measured := make([]string, 0, len(measureEfforts))
	for _, effort := range measureEfforts {
		_, outcome, err := c.Probe(ctx, model, measurePrompt, 1, effort)
		switch outcome {
		case probeAccepted:
			measured = append(measured, effort)
		case probeRefused:
		default:
			return nil, measureError("efforts", effort, outcome, err)
		}
	}
	if len(measured) == 0 {
		return nil, fmt.Errorf("measure efforts: every strength was refused: %w", ErrProviderUnavailable)
	}
	return measured, nil
}

func measureError(what, where string, outcome probeOutcome, err error) error {
	if err != nil {
		return err
	}
	if outcome == probeRefused {
		return fmt.Errorf("measure %s: the provider refused %s: %w", what, where, ErrProviderUnavailable)
	}
	return fmt.Errorf("measure %s: the provider accepted %s without an overflow: %w", what, where, ErrProviderUnavailable)
}
