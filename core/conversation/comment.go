package conversation

import (
	"fmt"
	"strings"
)

// Comment is a comment the person left in the panel: on one line of the file or
// change view, or on a canvas frame (Canvas names it; Path and Line are then empty).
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
		return "[댓글] 캔버스 " + c.Canvas + "\n" + strings.TrimSpace(c.Text)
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
	return head + "\n> " + strings.TrimRight(c.Quote, "\r\n") + "\n" + strings.TrimSpace(c.Text)
}
