package claude

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Window headers identify usage stops; the limit hook identifies spend stops.
func Options(base string) codex.Options {
	return codex.Options{
		ModelsURL: base + "/models?limit=100", URL: base + "/messages",
		Encode: encodeRequest, Decode: decodeMessages, Limit: spendLimit, Reject: reject, QuotaFromHeaders: quotaFromHeaders,
		Headers: map[string]string{"anthropic-version": "2023-06-01", "anthropic-beta": "thinking-binding-controls-2026-08-01"},
	}
}

// SubscriptionOptions keeps OAuth-specific identity and usage requests off key-based endpoints.
func SubscriptionOptions() codex.Options {
	opts := Options("https://api.anthropic.com/v1")
	opts.Headers["anthropic-beta"] = "oauth-2025-04-20,claude-code-20250219," + opts.Headers["anthropic-beta"]
	opts.Headers["x-app"] = "cli"
	opts.QuotaURL = "https://api.anthropic.com/api/oauth/usage"
	opts.Quota = subscriptionQuota
	return opts
}

func spendLimit(_ http.Header, body []byte) error {
	var payload struct {
		Error struct {
			Details struct {
				Code string `json:"error_code"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return nil
	}
	return codex.LimitCodeError(payload.Error.Details.Code)
}

func reject(status int, raw []byte, message string) error {
	if status == http.StatusBadRequest {
		if creditExhausted(raw) {
			return &codex.ErrCreditExhausted{Status: status, Body: message}
		}
		if strings.Contains(string(raw), "prompt is too long") {
			return fmt.Errorf("%w (HTTP 400): %s", codex.ErrContextOverflow, message)
		}
	}
	return nil
}

func creditExhausted(body []byte) bool {
	if strings.Contains(string(body), "credit balance is too low") {
		return true
	}
	var payload struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	return json.Unmarshal(body, &payload) == nil && strings.HasPrefix(payload.Error.Message, "You have reached your specified")
}
