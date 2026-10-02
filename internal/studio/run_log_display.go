package studio

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

const maxPublicDetailBytes = 32768

// Display text is never used as execution evidence. Remove credential-bearing
// lines before bounding; truncating first can expose an incomplete credential.
var publicPrivateKey = regexp.MustCompile(`(?s)-----BEGIN [^-]*PRIVATE KEY-----.*?(?:-----END [^-]*PRIVATE KEY-----|$)`)
var publicSensitiveLine = regexp.MustCompile(`(?i)(bearer\s|basic\s|api[_-]?key|access[_-]?token|refresh[_-]?token|secret[_-]?access[_-]?key|session[_-]?token|password|passwd|client[_-]?secret|authorization|cookie|private[_-]?reasoning|encrypted[_-]?content|claim[_-]?token|protected[_-]?private|modelclaims)`)
var publicToken = regexp.MustCompile(`\b(?:sk-[A-Za-z0-9_-]{16,}|gh[pousr]_[A-Za-z0-9_]{16,}|eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)\b`)
var publicBlockValue = regexp.MustCompile(`[:=]\s*[|>][+-]?[1-9]?[+-]?\s*(?:#.*)?$`)
var publicURLCredentials = regexp.MustCompile(`(https?://)[^\s/@]+:[^\s/@]+@`)

// PublicLogText bounds and removes recognizable protected content for public timelines.
// Owners retain the original text and identity in their receipt storage.
func PublicLogText(value string) string { return publicDisplayText(value) }

func publicDisplayText(value string) string {
	value = redactPublicJSON(value)
	value = publicPrivateKey.ReplaceAllString(value, "[비밀 키 가림]")
	value = redactPublicLines(value)
	value = publicToken.ReplaceAllString(value, "[토큰 가림]")
	value = publicURLCredentials.ReplaceAllString(value, "${1}[가림]@")
	if len(value) <= maxPublicDetailBytes {
		return value
	}
	value = value[:maxPublicDetailBytes]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value + "\n… 표시 상한 · 원본 기록은 보존됩니다."
}

// Tool results can encode a credential value on a different line from its key.
// Redact structured fields before the display-line filter; never return the
// original serialization when a protected field was found.
func redactPublicJSON(value string) string {
	var decoded any
	if json.Unmarshal([]byte(value), &decoded) != nil || !redactPublicJSONFields(decoded) {
		return value
	}
	raw, err := json.Marshal(decoded)
	if err != nil {
		return "[보호된 내용 가림]"
	}
	return string(raw)
}

func redactPublicJSONFields(value any) bool {
	changed := false
	switch node := value.(type) {
	case map[string]any:
		for key, child := range node {
			if publicSensitiveLine.MatchString(key) {
				node[key] = "[보호된 내용 가림]"
				changed = true
			} else if redactPublicJSONFields(child) {
				changed = true
			}
		}
	case []any:
		for _, child := range node {
			if redactPublicJSONFields(child) {
				changed = true
			}
		}
	}
	return changed
}

func redactPublicLines(value string) string {
	lines := strings.Split(value, "\n")
	protectedIndent := -1
	for i, line := range lines {
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if protectedIndent >= 0 && (indent > protectedIndent || strings.TrimSpace(line) == "") {
			lines[i] = "[보호된 내용 가림]"
			continue
		}
		protectedIndent = -1
		if publicSensitiveLine.MatchString(line) {
			lines[i] = "[보호된 내용 가림]"
			ending := strings.TrimSpace(line)
			if strings.HasSuffix(ending, ":") || publicBlockValue.MatchString(ending) {
				protectedIndent = indent
			}
		}
	}
	return strings.Join(lines, "\n")
}
