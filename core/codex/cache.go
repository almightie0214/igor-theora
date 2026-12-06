package codex

import (
	"regexp"
	"slices"
	"strconv"
)

var gptVersion = regexp.MustCompile(`^gpt-([0-9]+)(?:\.([0-9]+))?(?:-|$)`)
var modelSnapshot = regexp.MustCompile(`-[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
var extendedRetention = []string{
	"gpt-5.5", "gpt-5.5-pro", "gpt-5.4", "gpt-5.2", "gpt-5.1-codex-max",
	"gpt-5.1", "gpt-5.1-codex", "gpt-5.1-codex-mini", "gpt-5.1-chat-latest", "gpt-5", "gpt-5-codex", "gpt-4.1",
}

func openAICache(req Request, body map[string]any) {
	v := gptVersion.FindStringSubmatch(req.Model)
	if v == nil {
		return
	}
	major, _ := strconv.Atoi(v[1])
	minor, _ := strconv.Atoi(v[2])
	if major < 6 && (major != 5 || minor < 6) {
		if slices.Contains(extendedRetention, modelSnapshot.ReplaceAllString(req.Model, "")) {
			body["prompt_cache_retention"] = "24h"
		}
		return
	}
	body["prompt_cache_options"] = map[string]string{"ttl": "12h"}
	if len(req.LongCache) == 0 {
		return
	}
	items := make([]any, len(req.Items))
	for i, item := range req.Items {
		items[i] = item
	}
	for _, i := range req.LongCache {
		if i < 0 || i >= len(items) {
			continue
		}
		item := req.Items[i]
		if item.Kind != "message" || item.Role != "user" {
			continue
		}
		items[i] = item.messageBody(true)
	}
	body["input"] = items
}
