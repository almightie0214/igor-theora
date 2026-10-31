package claude

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Window headers identify usage stops; the limit hook identifies spend stops.
func Options(auth *codex.Auth) codex.Options {
	key := auth.IsAPIKey()
	opts := codex.Options{
		URL:              "https://api.anthropic.com/v1/messages",
		ModelsURL:        "https://api.anthropic.com/v1/models?limit=100",
		Encode:           func(req codex.Request) ([]byte, error) { return encodeRequest(req, !key) },
		Decode:           decodeProgress,
		Limit:            spendLimit,
		Quota:            claudeQuota,
		Reject:           reject,
		QuotaURL:         "https://api.anthropic.com/api/oauth/usage",
		QuotaFromHeaders: quotaFromHeaders,
		Headers: func(string) map[string]string {
			if key {
				return map[string]string{"anthropic-version": "2023-06-01",
					"anthropic-beta": "thinking-binding-controls-2026-08-01", "User-Agent": ""}
			}
			userAgent := ""
			if auth != nil {
				userAgent = auth.CurrentUserAgent()
			}
			return map[string]string{
				"anthropic-version": "2023-06-01",
				"anthropic-beta":    "oauth-2025-04-20,claude-code-20250219,thinking-binding-controls-2026-08-01",
				"User-Agent":        userAgent,
				"x-app":             "cli",
			}
		},
	}
	if key {
		opts.QuotaURL = ""
		opts.OrganizationHeader = "anthropic-organization-id"
	}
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
	if json.Unmarshal(body, &payload) == nil && payload.Error.Details.Code == "enforced_spend_limit_reached" {
		return &codex.ErrCreditExhausted{Status: http.StatusTooManyRequests}
	}
	return nil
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
