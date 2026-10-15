// Package claude supplies the Claude Messages protocol preset for codex.Client.
package claude

import (
	"github.com/almightie0214/igor-theora/core/codex"
)

// Options selects the Messages endpoint, headers, and streaming protocol.
// A usage 429 is recognized by codex.Client from the window headers.
func Options(auth *codex.Auth) codex.Options {
	return codex.Options{
		URL:              "https://api.anthropic.com/v1/messages",
		ModelsURL:        "https://api.anthropic.com/v1/models?limit=100",
		Encode:           encodeRequest,
		Decode:           decodeProgress,
		QuotaURL:         "https://api.anthropic.com/api/oauth/usage",
		QuotaFromHeaders: quotaFromHeaders,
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
