package engine

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/gitops"
)

const (
	lessonsFile     = "theora.lessons.md"
	lessonsMaxRunes = 12000
)

var lessonsHeader = regexp.MustCompile(`^<!-- theora-lessons through=[0-9]+\.[0-9]+ -->$`)

// readLessons returns the lessons body at the attempt's prepare base. A
// missing file yields no lessons; an unreadable or malformed file yields no
// lessons and one WARN, and never fails the run (DESIGN 17.35-1).
func (e *Engine) readLessons(ctx context.Context, a *attemptState, base string) string {
	data, err := e.deps.Git.FileAt(ctx, base, lessonsFile)
	if errors.Is(err, gitops.ErrFileNotFound) {
		return ""
	}
	reason := ""
	body := ""
	if err != nil {
		reason = "read failed: " + err.Error()
	} else {
		body, reason = parseLessons(string(data))
	}
	if reason != "" {
		e.deps.Logger.Warn("lessons skipped", "task", a.task.GoalID+"/"+a.task.ID, "reason", reason)
		return ""
	}
	return body
}

// parseLessons checks the first line and the size limit, and returns the body
// without the first line, or the reason the file is rejected.
func parseLessons(text string) (string, string) {
	if !utf8.ValidString(text) {
		return "", "not valid UTF-8"
	}
	if utf8.RuneCountInString(text) > lessonsMaxRunes {
		return "", "exceeds 12000 runes"
	}
	first, body, _ := strings.Cut(text, "\n")
	if !lessonsHeader.MatchString(strings.TrimSuffix(first, "\r")) {
		return "", "first line is not <!-- theora-lessons through=<run>.<index> -->"
	}
	return strings.TrimSpace(body), ""
}
