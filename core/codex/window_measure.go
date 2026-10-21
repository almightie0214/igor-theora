package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// The search range is the largest window current providers advertise. The
// prompt adds a few tokens, so the result is that much smaller than the real
// window (§8.3).
const (
	windowProbeMin = 1
	windowProbeMax = 4194304
)

// ErrWindowUnmeasured means the preset has no confirmed overflow response, so
// its windows can only be typed in by hand.
var ErrWindowUnmeasured = errors.New("window measurement is unsupported by this provider")

// MeasureWindow finds the largest max_tokens the model accepts. Only a preset
// with Options.WindowOverflow is measured: they answer an over-long request
// with one response the preset recognizes, and every other failure stops the
// search instead of being saved as a window.
func (c *Client) MeasureWindow(ctx context.Context, model string) (int, error) {
	if c.opts.WindowOverflow == nil {
		return 0, ErrWindowUnmeasured
	}
	if c.auth == nil {
		return 0, ErrNotLoggedIn
	}
	if _, err := c.prepareAuth(ctx); err != nil {
		return 0, err
	}
	accepted, err := c.probeWindow(ctx, model, windowProbeMin)
	if err != nil {
		return 0, err
	}
	if !accepted {
		return 0, errors.New("measure window: the first token count was refused")
	}
	lo, hi := windowProbeMin, windowProbeMax
	for lo < hi {
		next := lo + (hi-lo+1)/2
		accepted, err := c.probeWindow(ctx, model, next)
		if err != nil {
			return 0, err
		}
		if accepted {
			lo = next
		} else {
			hi = next - 1
		}
	}
	if accepted, err := c.probeWindow(ctx, model, lo); err != nil {
		return 0, err
	} else if !accepted {
		return 0, errors.New("measure window: the last accepted token count was refused again")
	}
	if accepted, err := c.probeWindow(ctx, model, lo+1); err != nil {
		return 0, err
	} else if accepted {
		return 0, errors.New("measure window: the next token count was accepted")
	}
	return lo, nil
}

// probeWindow reports whether the provider accepted one measured request.
// A refusal the preset recognizes is a window overflow; any other answer is an
// error, so a general 400 or 500 never becomes a window.
func (c *Client) probeWindow(ctx context.Context, model string, maxTokens int) (bool, error) {
	body, err := json.Marshal(map[string]any{
		"model": model, "stream": true, "max_tokens": maxTokens,
		"messages": []map[string]string{{"role": "user", "content": "hi"}},
	})
	if err != nil {
		return false, err
	}
	resp, sent, err := c.send(ctx, "", body)
	secrets := limitSecrets(sent.secrets, c.auth)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, fmt.Errorf("measure window: %w", ErrProviderUnavailable)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return measureAccepted(resp.Body, secrets)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err != nil {
		return false, fmt.Errorf("measure window: %w", ErrProviderUnavailable)
	}
	if c.opts.WindowOverflow(resp.StatusCode, raw) {
		return false, nil
	}
	return false, fmt.Errorf("measure window refused (HTTP %d): %s: %w", resp.StatusCode, safeBody(raw, secrets...), ErrProviderUnavailable)
}

// measureAccepted reads up to the first stream line. A chunk confirms the
// request; the caller closes the connection and never reads the completion.
// Reader failures keep the same redaction boundary as a completed stream: the
// transport can echo a credential in a broken chunked trailer.
func measureAccepted(r io.Reader, secrets []string) (bool, error) {
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 4096), 1<<20)
	for scan.Scan() {
		value, ok := strings.CutPrefix(scan.Text(), "data:")
		if !ok {
			continue
		}
		var chunk struct {
			Object string `json:"object"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(value)), &chunk) != nil || chunk.Object != "chat.completion.chunk" {
			return false, fmt.Errorf("measure window: the first stream line is not a completion chunk: %w", ErrProviderUnavailable)
		}
		return true, nil
	}
	if err := scan.Err(); err != nil {
		return false, fmt.Errorf("measure window: read stream line: %s: %w", scrub(err.Error(), secrets...), ErrProviderUnavailable)
	}
	return false, fmt.Errorf("measure window: the provider sent no stream line: %w", ErrProviderUnavailable)
}
