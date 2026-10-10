package engine

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLessonsCRLFSizeBoundary(t *testing.T) {
	t.Parallel()
	text := strings.ReplaceAll(lessonsAtPrepare, "\n", "\r\n")
	text = strings.Replace(text, "Checklist", strings.Repeat("가", lessonsMaxRunes-utf8.RuneCountInString(text))+"Checklist", 1)
	if utf8.RuneCountInString(text) != lessonsMaxRunes {
		t.Fatal("fixture is not at the raw rune limit")
	}
	body, reason := parseLessons(text)
	if reason != "" || body != lessonsBody(text) {
		t.Fatalf("CRLF at limit: body length %d, reason %q", len([]rune(body)), reason)
	}
	text = strings.Replace(text, "Checklist", "가Checklist", 1)
	if utf8.RuneCountInString(strings.ReplaceAll(text, "\r\n", "\n")) >= lessonsMaxRunes {
		t.Fatal("fixture's normalized form must be under the limit")
	}
	body, reason = parseLessons(text)
	if body != "" || !strings.Contains(reason, "12000") {
		t.Fatalf("CRLF over limit: body length %d, reason %q", len([]rune(body)), reason)
	}
}
