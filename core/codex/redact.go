package codex

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Redact returns a JSON-shaped copy, removing credentials without modifying
// the caller's request or response. HTTP headers are never recorded.
func Redact(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return "[unserializable]"
	}
	var out any
	if json.Unmarshal(raw, &out) != nil {
		return "[unserializable]"
	}
	return redactOwned(out)
}

func redactOwned(value any) any {
	var secrets []string
	collectSecrets(value, &secrets)
	return redactValue(value, secrets)
}

func secretKey(key string) bool {
	switch strings.ToLower(key) {
	case "access_token", "refresh_token", "id_token", "authorization", "code", "code_verifier", "api_key", "x-api-key":
		return true
	}
	return false
}

func collectSecrets(value any, secrets *[]string) {
	switch v := value.(type) {
	case map[string]any:
		for k, child := range v {
			if text, ok := child.(string); ok && secretKey(k) && text != "" {
				*secrets = append(*secrets, text)
			}
			collectSecrets(child, secrets)
		}
	case []any:
		for _, child := range v {
			collectSecrets(child, secrets)
		}
	}
}

func redactValue(value any, secrets []string) any {
	switch v := value.(type) {
	case map[string]any:
		for k, child := range v {
			if secretKey(k) {
				v[k] = "[redacted]"
			} else {
				v[k] = redactValue(child, secrets)
			}
		}
	case []any:
		for n, child := range v {
			v[n] = redactValue(child, secrets)
		}
	case string:
		return scrub(v, secrets...)
	}
	return value
}

func scrub(text string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "[redacted]")
		}
	}
	pattern := regexp.MustCompile(`(?i)("?(?:access_token|refresh_token|id_token|code_verifier|code|authorization|api_key|x-api-key)"?\s*[:=]\s*)("(?:[^"\\]|\\.)*"|[^\s&,}]+)`)
	text = pattern.ReplaceAllString(text, `${1}"[redacted]"`)
	bearer := regexp.MustCompile(`(?i)Bearer\s+[^\s",}]+`)
	text = bearer.ReplaceAllString(text, "Bearer [redacted]")
	key := regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]+`)
	return key.ReplaceAllString(text, "[redacted]")
}

func safeBody(raw []byte, secrets ...string) string {
	var value any
	if json.Unmarshal(raw, &value) == nil {
		encoded, err := json.Marshal(redactOwned(value))
		if err == nil {
			return scrub(string(encoded), secrets...)
		}
	}
	return scrub(string(raw), secrets...)
}
