package conversation

import (
	"regexp"
	"slices"
	"strings"
)

// Next is what the person may want to say after an answer. Apart is about something else, for a conversation of its own.
type Next struct {
	Text  string `json:"text"`
	Apart bool   `json:"apart,omitzero"`
}

var (
	nextBlock = regexp.MustCompile("(?m)^```next[ \t\r]*$")
	listMark  = regexp.MustCompile(`^(?:[-*+]|\d+\.)\s+`)
)

// splitNext takes the block at the end of an answer that says how the person may go on out of its text. The screen shows it as
// buttons, so nothing that shows, finds or keeps the answer has it.
func splitNext(text string) (string, []Next) {
	at := nextBlock.FindAllStringIndex(text, -1)
	if at == nil {
		return text, nil
	}
	last := at[len(at)-1]
	lines := strings.Split(strings.TrimSpace(text[last[1]:]), "\n")
	if end := len(lines) - 1; strings.TrimSpace(lines[end]) == "```" {
		lines = lines[:end]
	}
	if slices.ContainsFunc(lines, func(line string) bool { return strings.HasPrefix(line, "```") }) { // More follows it.
		return text, nil
	}
	var next []Next
	for _, line := range lines {
		line = strings.TrimSpace(line)
		// What begins with ! the message box runs in the person's terminal, outside of the sandbox.
		if words := listMark.ReplaceAllString(line, ""); words != "" && words[0] != '!' && len(next) < 3 {
			next = append(next, Next{words, strings.HasPrefix(line, "+ ")})
		}
	}
	return strings.TrimSpace(text[:last[0]]), next
}
