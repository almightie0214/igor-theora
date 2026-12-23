package conversation

import (
	"fmt"
	"strings"
)

// Comment is a comment the person sends ahead of their words: on one line of the file or
// change view, on a canvas frame (Canvas names it; Path and Line are then empty), or on words
// they selected (only Quote, and no Text when they just quote them).
type Comment struct {
	Canvas string `json:"canvas"`
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Turn   string `json:"turn"` // set for the change view: a turn number or "all"
	// Deleted marks a line the change removed; Line is then its number before the change.
	Deleted bool   `json:"deleted"`
	Quote   string `json:"quote"`
	Text    string `json:"text"`
}

// String is the comment as the assistant reads it, the one place its form is written.
func (c Comment) String() string {
	if c.Canvas != "" {
		return "[댓글] 캔버스 " + c.Canvas + "\n\n" + strings.TrimSpace(c.Text)
	}
	if c.Path == "" {
		quote := "> " + strings.ReplaceAll(strings.TrimSpace(c.Quote), "\n", "\n> ")
		return strings.TrimSpace(quote + "\n\n" + strings.TrimSpace(c.Text))
	}
	var where []string
	switch c.Turn {
	case "":
	case "all":
		where = append(where, "변경 대화 전체")
	default:
		where = append(where, "변경 턴 "+c.Turn)
	}
	if c.Deleted {
		where = append(where, "지운 줄")
	}
	head := fmt.Sprintf("[댓글] %s:%d", c.Path, c.Line)
	if len(where) > 0 {
		head += " (" + strings.Join(where, ", ") + ")"
	}
	if quote := strings.TrimRight(c.Quote, "\r\n"); strings.TrimSpace(quote) != "" {
		head += "\n> " + codeSpan(quote)
	}
	// The empty line keeps the text out of the quote where the words are drawn as Markdown.
	return head + "\n\n" + strings.TrimSpace(c.Text)
}

// codeSpan marks a line as code, so that Markdown keeps the signs in it.
func codeSpan(line string) string {
	fence := "`"
	for strings.Contains(line, fence) {
		fence += "`"
	}
	if len(fence) > 1 {
		line = " " + line + " "
	}
	return fence + line + fence
}
