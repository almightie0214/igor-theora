package codex

// CodexOptions selects the ChatGPT Responses protocol. Account credentials are
// read on every request so the preset also observes refreshed credentials.
func CodexOptions(auth *Auth) Options {
	return Options{
		URL:              "https://chatgpt.com/backend-api/codex/responses",
		QuotaURL:         "https://chatgpt.com/backend-api/wham/usage",
		QuotaFromHeaders: codexQuotaHeaders,
		Limit:            codexAccountLimit,
		Encode:           requestBody,
		Decode:           decodeProgress,
		Headers: func(run string) map[string]string {
			account := ""
			if auth != nil {
				account = auth.credentials().account
			}
			return map[string]string{
				"ChatGPT-Account-ID": account, "OpenAI-Beta": "responses=experimental",
				"Originator": "codex_cli_rs", "User-Agent": "codex_cli_rs", "session_id": run,
			}
		},
	}
}

// XAIOptions uses the Responses protocol without Codex headers or include.
func XAIOptions() Options {
	return Options{
		URL:              "https://api.x.ai/v1/responses",
		QuotaURL:         "https://cli-chat-proxy.grok.com/v1/billing?format=credits",
		ModelsURL:        "https://api.x.ai/v1/models",
		QuotaFromHeaders: xaiQuotaHeaders,
		Encode:           func(req Request) ([]byte, error) { return responsesBody(req, false) },
		Decode:           decodeProgress,
		Headers:          func(string) map[string]string { return map[string]string{} },
	}
}
