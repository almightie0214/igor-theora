package codex

import (
	"strconv"
	"strings"
)

const (
	acpQuotaWarning = "⚠"
	acpQuotaPrefix  = " Individual quota reached. Please upgrade your subscription to increase your limits. Resets in "
)

// Text matching is the only observed signal from agy ACP; an identical model-authored sentence cannot be distinguished here.
func acpQuotaError(text string) error {
	notice, ok := acpQuotaNotice(text)
	if !ok {
		return nil
	}
	return &ErrQuotaReached{Body: scrub(notice)}
}

func acpQuotaNotice(text string) (string, bool) {
	trimmed := strings.TrimSpace(text)
	rest, ok := strings.CutPrefix(trimmed, acpQuotaWarning)
	if !ok {
		return "", false
	}
	rest = strings.TrimPrefix(rest, "\ufe0f")
	rest, ok = strings.CutPrefix(rest, acpQuotaPrefix)
	if !ok {
		return "", false
	}
	duration, ok := strings.CutSuffix(rest, ".")
	if !ok || !acpQuotaDuration(duration) {
		return "", false
	}
	return trimmed, true
}

func acpQuotaDuration(s string) bool {
	if s == "" {
		return false
	}
	const units = "dhms"
	next := 0
	for i := 0; i < len(s); {
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start || i >= len(s) {
			return false
		}
		if _, err := strconv.Atoi(s[start:i]); err != nil {
			return false
		}
		offset := strings.IndexByte(units[next:], s[i])
		if offset < 0 {
			return false
		}
		next += offset + 1
		i++
	}
	return true
}
