package agent

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const replyPrefixLimit = 256 * 1024

// replyPrefix reads accumulated reply arguments, not arbitrary tool arguments.
// ok means a top-level text string has a safe preview, not that the reply is
// complete or valid under parseDesignReply. Callers must discard earlier preview
// when ok becomes false, and must still validate the final reply normally.
// Malformed input, duplicate keys and oversized text return no preview.
func replyPrefix(raw string) (text string, ok bool) {
	p := readReplyPrefix(raw)
	if p.bad || !p.found || p.capped {
		return "", false
	}
	return p.text, true
}

// readReplyPrefix retains a bounded public string while still checking later JSON.
func readReplyPrefix(raw string) replyPrefixReader {
	p := replyPrefixReader{raw: raw}
	if c := p.next(); c != '{' {
		p.bad = p.bad || c != 0
		return p
	}
	done := p.container(0, true)
	if done {
		p.next()
	}
	p.bad = p.bad || (done && p.pos != len(raw))
	return p
}

type replyPrefixReader struct {
	raw    string
	pos    int
	bad    bool
	capped bool
	found  bool
	text   string
}

// next skips only JSON whitespace. Zero means end of input; a literal NUL is
// invalid JSON and is marked bad rather than mistaken for a stream boundary.
func (p *replyPrefixReader) next() byte {
	for p.pos < len(p.raw) {
		c := p.raw[p.pos]
		if !strings.ContainsRune(" \t\r\n", rune(c)) {
			p.bad = p.bad || c == 0
			return c
		}
		p.pos++
	}
	return 0
}

func (p *replyPrefixReader) take(want byte) bool {
	c := p.next()
	if c == 0 {
		return false
	}
	if c != want {
		p.bad = true
		return false
	}
	p.pos++
	return true
}

func (p *replyPrefixReader) container(depth int, object bool) bool {
	if depth >= 64 {
		p.bad = true
		return false
	}
	p.pos++ // opening brace or bracket
	end := byte(']')
	if object {
		end = '}'
	}
	if p.next() == end {
		p.pos++
		return true
	}
	keys := map[string]bool{}
	for {
		public := false
		if object {
			key, done := p.string(false)
			if !done {
				return false
			}
			if keys[key] {
				p.bad = true
				return false
			}
			keys[key] = true
			public = depth == 0 && key == "text"
			if !p.take(':') {
				return false
			}
		}
		if !p.value(depth+1, public) {
			return false
		}
		if p.next() == end {
			p.pos++
			return true
		}
		if !p.take(',') {
			return false
		}
	}
}

func (p *replyPrefixReader) value(depth int, public bool) bool {
	c := p.next()
	if public {
		if c != '"' {
			p.bad = p.bad || c != 0
			return false
		}
		p.found = true
		var done bool
		p.text, done = p.string(true)
		return done
	}
	switch c {
	case 0:
		return false
	case '"':
		_, done := p.string(false)
		return done
	case '{', '[':
		return p.container(depth, c == '{')
	case 't':
		return p.literal("true")
	case 'f':
		return p.literal("false")
	case 'n':
		return p.literal("null")
	default:
		return p.number()
	}
}

func (p *replyPrefixReader) literal(word string) bool {
	for i := range word {
		if p.pos == len(p.raw) {
			return false
		}
		if p.raw[p.pos] != word[i] {
			p.bad = true
			return false
		}
		p.pos++
	}
	return true
}

func (p *replyPrefixReader) number() bool {
	if p.raw[p.pos] == '-' {
		p.pos++
	}
	if p.pos == len(p.raw) {
		return false
	}
	if p.raw[p.pos] == '0' {
		p.pos++
	} else if !p.digits() {
		return false
	}
	if p.pos < len(p.raw) && p.raw[p.pos] == '.' {
		p.pos++
		if !p.digits() {
			return false
		}
	}
	if p.pos < len(p.raw) && strings.ContainsRune("eE", rune(p.raw[p.pos])) {
		p.pos++
		if p.pos < len(p.raw) && strings.ContainsRune("+-", rune(p.raw[p.pos])) {
			p.pos++
		}
		return p.digits()
	}
	return true
}

func (p *replyPrefixReader) digits() bool {
	start := p.pos
	for p.pos < len(p.raw) && p.raw[p.pos] >= '0' && p.raw[p.pos] <= '9' {
		p.pos++
	}
	if start == p.pos {
		p.bad = p.pos < len(p.raw)
		return false
	}
	return true
}

func (p *replyPrefixReader) string(public bool) (string, bool) {
	if !p.take('"') {
		return "", false
	}
	var out strings.Builder
	for p.pos < len(p.raw) {
		if p.raw[p.pos] == '"' {
			p.pos++
			return out.String(), true
		}
		r, done := p.character()
		if !done {
			return out.String(), false
		}
		if public && (p.capped || out.Len()+utf8.RuneLen(r) > replyPrefixLimit) {
			p.capped = true
		} else {
			out.WriteRune(r)
		}
	}
	return out.String(), false
}

func (p *replyPrefixReader) character() (rune, bool) {
	c := p.raw[p.pos]
	if c < 0x20 {
		p.bad = true
		return 0, false
	}
	if c == '\\' {
		p.pos++
		return p.escape()
	}
	if !utf8.FullRuneInString(p.raw[p.pos:]) {
		return 0, false
	}
	r, size := utf8.DecodeRuneInString(p.raw[p.pos:])
	if r == utf8.RuneError && size == 1 {
		p.bad = true
		return 0, false
	}
	p.pos += size
	return r, true
}

func (p *replyPrefixReader) escape() (rune, bool) {
	if p.pos == len(p.raw) {
		return 0, false
	}
	c := p.raw[p.pos]
	p.pos++
	if i := strings.IndexByte("\"\\/bfnrt", c); i >= 0 {
		return rune("\"\\/\b\f\n\r\t"[i]), true
	}
	if c != 'u' {
		p.bad = true
		return 0, false
	}
	r, done := p.hex()
	if !done || !utf16.IsSurrogate(r) {
		return r, done
	}
	if r >= 0xDC00 {
		p.bad = true
		return 0, false
	}
	if !p.literal("\\u") {
		return 0, false
	}
	low, done := p.hex()
	if !done {
		return 0, false
	}
	if low < 0xDC00 || low > 0xDFFF {
		p.bad = true
		return 0, false
	}
	return utf16.DecodeRune(r, low), true
}

func (p *replyPrefixReader) hex() (rune, bool) {
	var r rune
	for i := 0; i < 4; i++ {
		if p.pos == len(p.raw) {
			return 0, false
		}
		c := p.raw[p.pos]
		if c >= 'A' && c <= 'F' {
			c += 'a' - 'A'
		}
		n := strings.IndexByte("0123456789abcdef", c)
		if n < 0 {
			p.bad = true
			return 0, false
		}
		r = r*16 + rune(n)
		p.pos++
	}
	return r, true
}
