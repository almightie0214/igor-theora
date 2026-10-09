// Package claude supplies the Claude Messages protocol preset for codex.Client.
package claude

import (
	"net/http"
	"strconv"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Options selects the Messages endpoint, headers, and streaming protocol.
func Options(auth *codex.Auth) codex.Options {
	return codex.Options{
		URL:              "https://api.anthropic.com/v1/messages",
		ModelsURL:        "https://api.anthropic.com/v1/models?limit=100",
		Encode:           encodeRequest,
		Decode:           decodeStream,
		QuotaURL:         "https://api.anthropic.com/api/oauth/usage",
		QuotaFromHeaders: quotaFromHeaders,
		Limit:            accountLimit,
		Headers: func(string) map[string]string {
			userAgent := ""
			if auth != nil {
				userAgent = auth.CurrentUserAgent()
			}
			return map[string]string{
				"anthropic-version": "2023-06-01",
				"anthropic-beta":    "oauth-2025-04-20,claude-code-20250219",
				"User-Agent":        userAgent,
				"x-app":             "cli",
			}
		},
	}
}

// accountLimit treats only unified-status rejected as exhaustion.
// Any other status, including a missing header, keeps the client backoff.
func accountLimit(h http.Header, _ []byte) error {
	if h.Get("anthropic-ratelimit-unified-status") != "rejected" {
		return nil
	}
	until, _ := headerUnix(h.Get("anthropic-ratelimit-unified-reset"))
	return &codex.ErrAccountExhausted{Until: until}
}

func headerUnix(value string) (time.Time, bool) {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 0 {
		return time.Time{}, false
	}
	return time.Unix(n, 0).UTC(), true
}
