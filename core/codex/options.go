package codex

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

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

// services are what Theora knows of a service beyond the format it is called in: how it tells that the credit ran out,
// where it tells the balance, and what it wants in a request. A service is known by the host of its address, which is the
// same whether Theora has a name for it or the person wrote it down.
var services = map[string]func(o *Options, format string){
	"inference.coralbricks.ai": coral,
	"tokenharbor.ai":           tokenHarbor,
	"api-cdn.thehive.ai":       hive,
}

// AtAddress adds to the options of a format what the service at the address does in its own way.
func (o Options) AtAddress(base, format string) Options {
	if address, err := url.Parse(base); err == nil {
		if own := services[strings.ToLower(address.Hostname())]; own != nil {
			own(&o, format)
		}
	}
	return o
}

func coral(o *Options, format string) {
	o.QuotaURL, o.Quota = "https://inference.coralbricks.ai/v1/quota", coralQuota
	o.Reject = func(status int, raw []byte, message string) error {
		if status == http.StatusNotFound {
			switch responseErrorCode(raw) {
			case "model_not_accepted", "model_retired":
				return &ErrModelUnsupported{Status: status, Body: message}
			}
		}
		return nil
	}
	if format == "responses" {
		o.Encode = func(req Request) ([]byte, error) { return responsesBody(req, "coral") }
		o.Decode = decodeWithoutReasoning
	}
}

func decodeWithoutReasoning(r io.Reader, stream Stream) (Response, error) {
	result, err := decodeResponses(r, stream)
	result.Items = slices.DeleteFunc(result.Items, func(item Item) bool { return item.Kind == "reasoning" })
	return result, err
}

func tokenHarbor(o *Options, format string) {
	o.Headers = maps.Clone(o.Headers)
	if o.Headers == nil {
		o.Headers = map[string]string{}
	}
	// It turns down a call that may take more than half of the balance unless the caller says yes to it.
	o.Headers["x-th-confirm-spend"] = "true"
	o.Reject = func(status int, _ []byte, message string) error {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil
		}
		return &ErrCreditExhausted{Status: status, Body: message}
	}
	o.Limit = func(header http.Header, _ []byte) error {
		if header.Get("Retry-After") != "" {
			return nil
		}
		return &ErrCreditExhausted{Status: http.StatusTooManyRequests}
	}
	if format == "responses" {
		o.Encode = func(req Request) ([]byte, error) { return responsesBody(req, "tokenharbor") }
		o.Decode = decodeWithoutReasoning
	}
}

func hive(o *Options, _ string) {
	o.Reject = func(status int, _ []byte, message string) error {
		if status == http.StatusMethodNotAllowed {
			return &ErrCreditExhausted{Status: status, Body: message}
		}
		return nil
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
		ModelsURL:        "https://api.x.ai/v1/models", // that of language-models tells no context size
		Limit:            codexBodyLimit,
		QuotaFromHeaders: xaiQuotaHeaders,
		Encode:           func(req Request) ([]byte, error) { return responsesBody(req, "xai") },
		Decode:           decodeResponses,
	}
}
