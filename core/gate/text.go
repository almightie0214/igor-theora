package gate

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const TextLimit = 64 << 10

type Text struct {
	buf   strings.Builder
	total int
}

func (g *Text) Add(part string) {
	g.total += len(part)
	if room := TextLimit - g.buf.Len(); room > 0 {
		g.buf.WriteString(part[:min(room, len(part))])
	}
}

func (g *Text) String() string {
	raw := g.buf.String()
	if g.total == len(raw) && utf8.ValidString(raw) {
		return raw
	}
	kept, size := 0, 0
	for at := 0; at < len(raw); {
		if !utf8.FullRuneInString(raw[at:]) && g.total > len(raw) {
			break // The bounded prefix ended inside a rune.
		}
		r, width := utf8.DecodeRuneInString(raw[at:])
		encoded := width
		if r == utf8.RuneError && width == 1 {
			encoded = utf8.RuneLen(utf8.RuneError)
		}
		next := at + width
		marker := ""
		if next < g.total && size+encoded+40 > TextLimit {
			marker = fmt.Sprintf("\n[truncated %d bytes]", g.total-next)
		}
		if size+encoded+len(marker) > TextLimit {
			break
		}
		kept, size, at = next, size+encoded, next
	}
	text := string([]rune(raw[:kept]))
	if kept < g.total {
		text += fmt.Sprintf("\n[truncated %d bytes]", g.total-kept)
	}
	return text
}
