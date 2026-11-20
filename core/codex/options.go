package codex

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
)

// Account credentials are read on every request so a refresh is visible to the next call.
func CodexOptions(auth *Auth) Options {
	if auth.IsAPIKey() {
		return Options{
			URL:                "https://api.openai.com/v1/responses",
			ModelsURL:          "https://api.openai.com/v1/models",
			OrganizationHeader: "openai-organization",
			Encode:             requestBody,
			Decode:             decodeProgress,
			Headers:            func(string) map[string]string { return nil },
			Limit:              codexKeyLimit,
			Reject: func(status int, raw []byte, message string) error {
				if status == http.StatusNotFound && responseErrorCode(raw) == "model_not_found" {
					return &ErrModelUnsupported{Status: status, Body: message}
				}
				return nil
			},
		}
	}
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
		Decode:  decodeWithoutReasoning,
		Limit: func(_ http.Header, body []byte) error {
			return LimitCodeError(responseErrorCode(body))
		},
	}
}

func decodeWithoutReasoning(r io.Reader, observer StreamObserver) (Response, error) {
	result, err := decodeProgress(r, observer)
	result.Items = slices.DeleteFunc(result.Items, func(item Item) bool { return item.Kind == "reasoning" })
	return result, err
}

func TokenHarborOptions() Options {
	return Options{
		URL:       "https://tokenharbor.ai/v1/responses",
		ModelsURL: "https://tokenharbor.ai/v1/models",
		Encode:    func(req Request) ([]byte, error) { return responsesBody(req, false) },
		Decode:    decodeWithoutReasoning,
		Headers:   func(string) map[string]string { return map[string]string{"x-th-confirm-spend": "true"} },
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
		Headers:   func(string) map[string]string { return map[string]string{} },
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
		URL:        "https://aiplatform.googleapis.com/v1/projects/{project}/locations/global/publishers/google/models/{model}:streamGenerateContent?alt=sse",
		ModelsURL:  "https://aiplatform.googleapis.com/v1beta1/publishers/google/models?view=PUBLISHER_MODEL_VIEW_BASIC&pageSize=100",
		Headers:    func(string) map[string]string { return nil },
		ListModels: vertexModels,
		Encode:     geminiBody,
		Decode:     decodeGemini,
	}
}

func vertexModels(data []byte) (map[string]CatalogModel, string, error) {
	var body struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"publisherModels"`
		Next string `json:"nextPageToken"`
	}
	if json.Unmarshal(data, &body) != nil || body.Models == nil {
		return nil, "", fmt.Errorf("invalid model list JSON")
	}
	models := map[string]CatalogModel{}
	for _, model := range body.Models {
		parts := strings.Split(model.Name, "/")
		id := parts[len(parts)-1]
		if strings.HasPrefix(id, "gemini-") {
			models[id] = CatalogModel{}
		}
	}
	return models, body.Next, nil
}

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
