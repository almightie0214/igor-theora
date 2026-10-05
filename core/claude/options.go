// Package claude supplies the Claude Messages protocol preset for codex.Client.
package claude

import "github.com/almightie0214/igor-theora/core/codex"

// Options selects the Messages endpoint and request format.
// Response decoding is not supplied by this request-only preset yet.
func Options(auth *codex.Auth) codex.Options {
	userAgent := ""
	if auth != nil {
		userAgent = auth.UserAgent
	}
	return codex.Options{
		URL:    "https://api.anthropic.com/v1/messages",
		Encode: encodeRequest,
		Headers: func(string) map[string]string {
			return map[string]string{
				"anthropic-version": "2023-06-01",
				"anthropic-beta":    "oauth-2025-04-20,claude-code-20250219",
				"User-Agent":        userAgent,
				"x-app":             "cli",
			}
		},
	}
}
