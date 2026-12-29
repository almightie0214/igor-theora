package codex

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"

	"github.com/almightie0214/igor-theora/core/lang"
)

func CodexOptions() Options {
	return Options{
		URL:              "https://chatgpt.com/backend-api/codex/responses",
		ModelsURL:        "https://chatgpt.com/backend-api/codex/models",
		QuotaURL:         "https://chatgpt.com/backend-api/wham/usage",
		Quota:            codexQuota,
		QuotaFromHeaders: codexQuotaHeaders,
		Limit:            codexBodyLimit,
		Encode:           subscriptionBody,
		Decode:           decodeResponses,
		RouteHeader:      "x-codex-turn-state",
		Headers:          map[string]string{"OpenAI-Beta": "responses=experimental", "Originator": "codex_cli_rs"},
	}
}

func subscriptionBody(req Request) ([]byte, error) {
	if req.DeveloperContract && req.Instructions != "" {
		// The subscription endpoint does not reuse the instructions field.
		contract := Item{Kind: "message", Role: "developer", Text: req.Instructions}
		req.Items = append([]Item{contract}, req.Items...)
		req.Instructions = lang.Say("Follow the developer message.")
	}
	return responsesBody(req, "chatgpt")
}

func OpenAIOptions() Options {
	return Options{
		URL:       "https://api.openai.com/v1/responses",
		ModelsURL: "https://api.openai.com/v1/models",
		Encode:    func(req Request) ([]byte, error) { return responsesBody(req, "openai") },
		Decode:    decodeResponses,
		Limit:     codexBodyLimit,
		Reject: func(status int, raw []byte, message string) error {
			if status == http.StatusNotFound && responseErrorCode(raw) == "model_not_found" {
				return &ErrModelUnsupported{Status: status, Body: message}
			}
			return nil
		},
	}
}

func GeminiOptions(base string) Options {
	return Options{URL: base + "/models/{model}:streamGenerateContent?alt=sse", ModelsURL: base + "/models", Encode: geminiBody, Decode: decodeGemini}
}

func ChatOptions(base string) Options {
	return Options{URL: base + "/chat/completions", ModelsURL: base + "/models", Encode: completionsBody, Decode: decodeCompletions, Limit: codexBodyLimit}
}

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
		Encode: func(req Request) ([]byte, error) { return responsesBody(req, "coral") },
		Decode: decodeWithoutReasoning,
		Limit: func(_ http.Header, body []byte) error {
			return LimitCodeError(responseErrorCode(body))
		},
	}
}

func decodeWithoutReasoning(r io.Reader, stream Stream) (Response, error) {
	result, err := decodeResponses(r, stream)
	result.Items = slices.DeleteFunc(result.Items, func(item Item) bool { return item.Kind == "reasoning" })
	return result, err
}

func TokenHarborOptions() Options {
	return Options{
		URL:       "https://tokenharbor.ai/v1/responses",
		ModelsURL: "https://tokenharbor.ai/v1/models",
		Encode:    func(req Request) ([]byte, error) { return responsesBody(req, "tokenharbor") },
		Decode:    decodeWithoutReasoning,
		Headers:   map[string]string{"x-th-confirm-spend": "true"},
		Reject: func(status int, _ []byte, message string) error {
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return nil
			}
			return &ErrCreditExhausted{Status: status, Body: message}
		},
		Limit: func(header http.Header, _ []byte) error {
			if header.Get("Retry-After") != "" {
				return nil
			}
			return &ErrCreditExhausted{Status: http.StatusTooManyRequests}
		},
	}
}

func HiveOptions() Options {
	return Options{
		URL:       "https://api-cdn.thehive.ai/api/v3/chat/completions",
		ModelsURL: "https://api-cdn.thehive.ai/api/v3/models",
		Encode:    completionsBody,
		Decode:    decodeCompletions,
		Reject: func(status int, _ []byte, message string) error {
			if status == http.StatusMethodNotAllowed {
				return &ErrCreditExhausted{Status: status, Body: message}
			}
			return nil
		},
	}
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

func VertexOptions() Options {
	return Options{
		URL:       "https://aiplatform.googleapis.com/v1/projects/{project}/locations/global/publishers/google/models/{model}:streamGenerateContent?alt=sse",
		ModelsURL: "https://aiplatform.googleapis.com/v1beta1/publishers/google/models?view=PUBLISHER_MODEL_VIEW_BASIC&pageSize=100",
		Encode:    geminiBody,
		Decode:    decodeGemini,
	}
}

func XAIOptions() Options {
	return Options{
		URL:              "https://api.x.ai/v1/responses",
		ModelsURL:        "https://api.x.ai/v1/language-models",
		Limit:            codexBodyLimit,
		QuotaFromHeaders: xaiQuotaHeaders,
		Encode:           func(req Request) ([]byte, error) { return responsesBody(req, "xai") },
		Decode:           decodeResponses,
	}
}
