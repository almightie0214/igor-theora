package codex

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
)

// CodexOptions selects the ChatGPT Responses protocol. Account credentials are
// read on every request so the preset also observes refreshed credentials.
func CodexOptions(auth *Auth) Options {
	return Options{
		URL:              "https://chatgpt.com/backend-api/codex/responses",
		QuotaURL:         "https://chatgpt.com/backend-api/wham/usage",
		Quota:            codexQuota,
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

// CoralOptions uses Bearer API keys and omits reasoning from saved responses.
func CoralOptions() Options {
	return Options{
		URL:       "https://inference.coralbricks.ai/v1/responses",
		ModelsURL: "https://inference.coralbricks.ai/v1/models",
		QuotaURL:  "https://inference.coralbricks.ai/v1/quota",
		Quota:     coralQuota,
		Reject: func(status int, raw []byte, message string) error {
			if status == http.StatusNotFound {
				switch responseErrorCode(raw) {
				case "model_not_accepted", "model_retired":
					return &ErrModelUnsupported{Status: status, Body: message}
				}
			}
			return nil
		},
		Encode:  func(req Request) ([]byte, error) { return responsesBody(req, false) },
		Headers: func(string) map[string]string { return nil },
		Decode: func(r io.Reader, observer StreamObserver) (Response, error) {
			result, err := decodeProgress(r, observer)
			result.Items = slices.DeleteFunc(result.Items, func(item Item) bool { return item.Kind == "reasoning" })
			return result, err
		},
		Limit: func(_ http.Header, body []byte) error {
			if responseErrorCode(body) == "insufficient_credits" {
				return &ErrCreditExhausted{Status: http.StatusTooManyRequests}
			}
			return nil
		},
	}
}

// HiveOptions uses Bearer API keys and the Chat Completions protocol.
// Hive refuses an over-long window with a 400 whose error message has no
// numbers; that single response is the overflow signal MeasureWindow can use.
func HiveOptions() Options {
	return Options{
		URL:       "https://api-cdn.thehive.ai/api/v3/chat/completions",
		ModelsURL: "https://api-cdn.thehive.ai/api/v3/models",
		Encode:    completionsBody,
		Decode:    decodeCompletions,
		Headers:   func(string) map[string]string { return map[string]string{} },
		WindowOverflow: func(status int, body []byte) bool {
			return status == http.StatusBadRequest && strings.Contains(hiveErrorMessage(body), "reduce the length of the messages or completion")
		},
		Reject: func(status int, _ []byte, message string) error {
			if status == http.StatusMethodNotAllowed {
				return &ErrCreditExhausted{Status: status, Body: message}
			}
			return nil
		},
	}
}

// hiveErrorMessage returns the message of a Hive error body. Only the message
// fields carry the confirmed overflow wording, so a diagnostic elsewhere in the
// JSON never classifies a general refusal as an overflow. JSON escapes in the
// message decode normally, and a body without that shape has no message.
func hiveErrorMessage(body []byte) string {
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
		if text := jsonText(field); text != "" {
			return text
		}
	}
	return ""
}

// jsonText decodes a JSON string, or the message field of a JSON object.
func jsonText(raw json.RawMessage) string {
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

func responseErrorCode(body []byte) string {
	var payload struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return ""
	}
	return payload.Error.Code
}

// XAIOptions uses the Responses protocol without Codex headers or include.
func XAIOptions() Options {
	return Options{
		URL:              "https://api.x.ai/v1/responses",
		QuotaURL:         "https://cli-chat-proxy.grok.com/v1/billing?format=credits",
		Quota:            xaiQuota,
		ModelsURL:        "https://api.x.ai/v1/models",
		QuotaFromHeaders: xaiQuotaHeaders,
		Encode:           func(req Request) ([]byte, error) { return responsesBody(req, false) },
		Decode:           decodeProgress,
		Headers:          func(string) map[string]string { return map[string]string{} },
	}
}
