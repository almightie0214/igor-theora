package engine

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLessonsCRLFSizeBoundary(t *testing.T) {
	t.Parallel()
	text := strings.ReplaceAll(lessonsAtPrepare, "\n", "\r\n")
	text = strings.Replace(text, "Checklist", strings.Repeat("가", 30000-utf8.RuneCountInString(text))+"Checklist", 1)
	body, reason := parseLessons(text)
	if reason != "" || body != lessonsBody(text) {
		t.Fatalf("large CRLF: body length %d, reason %q", len([]rune(body)), reason)
	}
	if lessonsFallbackRunes != 12000 {
		t.Fatal("fallback budget must remain 12000 runes")
	}
}
