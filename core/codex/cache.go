package codex

import (
	"regexp"
	"slices"
	"strconv"
	"time"
)

var gptVersion = regexp.MustCompile(`^gpt-([0-9]+)(?:\.([0-9]+))?(?:-|$)`)
var modelSnapshot = regexp.MustCompile(`-[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
var extendedRetention = []string{
	"gpt-5.5", "gpt-5.5-pro", "gpt-5.4", "gpt-5.2", "gpt-5.1-codex-max",
	"gpt-5.1", "gpt-5.1-codex", "gpt-5.1-codex-mini", "gpt-5.1-chat-latest", "gpt-5", "gpt-5-codex", "gpt-4.1",
}

// cacheKept is how long an endpoint is asked to keep what a model took in, as it is sent. It is empty for a model that
// is not asked. marked tells that the breakpoints are marked on the items.
func cacheKept(endpoint, model string) (ttl string, marked bool) {
	if endpoint == "coral" {
		return "30m", false
	}
	v := gptVersion.FindStringSubmatch(model)
	if endpoint != "openai" || v == nil {
		return "", false
	}
	major, _ := strconv.Atoi(v[1])
	minor, _ := strconv.Atoi(v[2])
	if major > 5 || major == 5 && minor > 5 {
		return "12h", true
	}
	if slices.Contains(extendedRetention, modelSnapshot.ReplaceAllString(model, "")) {
		return "24h", false
	}
	return "", false
}

// CacheKept is how long a provider keeps what a model took in, or zero when that is not known.
func CacheKept(provider, model string) time.Duration {
	ttl, _ := cacheKept(provider, model)
	kept, _ := time.ParseDuration(ttl) // Without one it is not known.
	return kept
}

// openAICache marks the long cache breakpoints on input, the request items in the form they are sent.
func openAICache(req Request, input []any, body map[string]any) {
	ttl, marked := cacheKept("openai", req.Model)
	if !marked {
		if ttl != "" {
			body["prompt_cache_retention"] = ttl
		}
		return
	}
	body["prompt_cache_options"] = map[string]string{"ttl": ttl}
	for _, i := range req.LongCache {
		if i < 0 || i >= len(input) {
			continue
		}
		item := req.Items[i]
		if item.Kind != "message" || item.Role != "user" {
			continue
		}
		input[i] = item.messageBody(File.sent, true)
	}
}
