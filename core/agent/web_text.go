package agent

import (
	"html"
	"net/url"
	"strings"
	"unicode"
)

func pageText(mediaType string, body []byte, base *url.URL) string {
	source := strings.ToValidUTF8(string(body), "\uFFFD")
	if mediaType != "text/html" && mediaType != "application/xhtml+xml" {
		return source
	}
	p := webTextPage{base: base}
	for source != "" {
		i := strings.IndexByte(source, '<')
		if i < 0 {
			i = len(source)
		}
		p.write(html.UnescapeString(source[:i]))
		source = source[i:]
		if source == "" {
			break
		}
		tag, n := scanWebTag(source)
		if n == 0 {
			p.write("<")
			source = source[1:]
			continue
		}
		source = source[n:]
		if webHiddenTag(tag.name) && !tag.closing {
			if !tag.selfClosing {
				source = skipWebElement(source, tag.name)
			}
			continue
		}
		p.tag(tag)
	}
	p.endLink()
	if p.title.text.Len() == 0 {
		return p.out.text.String()
	}
	if p.out.text.Len() == 0 {
		return p.title.text.String()
	}
	return p.title.text.String() + "\n" + p.out.text.String()
}

type webTextPage struct {
	out, title   webTextWriter
	inTitle, pre bool
	link         string
	base         *url.URL
}

func (p *webTextPage) write(s string) {
	if p.inTitle {
		p.title.write(s, false)
	} else {
		p.out.write(s, p.pre)
	}
}

func (p *webTextPage) endLink() {
	if p.link != "" {
		p.out.write(" <"+p.link+">", p.pre)
		p.link = ""
	}
}

func (p *webTextPage) tag(tag webTag) {
	if tag.name == "title" {
		p.inTitle = !tag.closing
		return
	}
	if p.inTitle {
		return
	}
	if tag.name == "a" {
		p.endLink()
		if !tag.closing {
			p.link = webLink(tag.href, p.base)
		}
	}
	p.out.tag(tag)
	if tag.name == "pre" {
		p.pre = !tag.closing
	}
}

type webTag struct {
	name, href           string
	closing, selfClosing bool
}

// A '<' that cannot start a complete tag is ordinary text. Quoted attributes
// may contain '>', so searching for the next '>' alone would lose article text.
func scanWebTag(s string) (webTag, int) {
	var tag webTag
	if strings.HasPrefix(s, "<!--") {
		if i := strings.Index(s[4:], "-->"); i >= 0 {
			return tag, i + 7
		}
		return tag, len(s)
	}
	i := 1
	if i < len(s) && s[i] == '/' {
		tag.closing = true
		i++
	}
	start := i
	if i >= len(s) || !webTagLetter(s[i]) {
		if strings.HasPrefix(s, "<!") || strings.HasPrefix(s, "<?") {
			if end := strings.IndexByte(s, '>'); end >= 0 {
				return tag, end + 1
			}
		}
		return tag, 0
	}
	for i < len(s) && webTagNameByte(s[i]) {
		i++
	}
	tag.name = strings.ToLower(s[start:i])
	end := webTagEnd(s, i)
	if end < 0 {
		return webTag{}, 0
	}
	tag.selfClosing = s[end-1] == '/'
	tag.href = webHref(s[i:end])
	return tag, end + 1
}

func webTagNameByte(c byte) bool {
	return webTagLetter(c) || c >= '0' && c <= '9' || c == ':' || c == '-'
}

func webTagEnd(s string, i int) int {
	var quote byte
	for ; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '<':
			return -1
		case '>':
			return i
		}
	}
	return -1
}

func webTagLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func webHref(attrs string) string {
	for attrs != "" {
		attrs = strings.TrimLeft(attrs, " \t\r\n\f/")
		i := strings.IndexAny(attrs, "= \t\r\n\f")
		if i < 0 {
			return ""
		}
		name := attrs[:i]
		attrs = strings.TrimLeft(attrs[i:], " \t\r\n\f")
		if !strings.HasPrefix(attrs, "=") {
			continue
		}
		attrs = strings.TrimLeft(attrs[1:], " \t\r\n\f")
		value := ""
		if attrs != "" && (attrs[0] == '\'' || attrs[0] == '"') {
			i = strings.IndexByte(attrs[1:], attrs[0])
			if i < 0 {
				return ""
			}
			value, attrs = attrs[1:i+1], attrs[i+2:]
		} else {
			i = strings.IndexAny(attrs, " \t\r\n\f")
			if i < 0 {
				i = len(attrs)
			}
			value, attrs = attrs[:i], attrs[i:]
		}
		if strings.EqualFold(name, "href") {
			return html.UnescapeString(value)
		}
	}
	return ""
}

func webHiddenTag(name string) bool {
	switch name {
	case "script", "style", "noscript", "template", "svg", "iframe":
		return true
	}
	return false
}

// Raw-text elements can contain apparent markup (including incomplete tags).
// Only their own closing tag ends them; nested templates/SVG use a stack.
func skipWebElement(source, name string) string {
	stack := []string{name}
	for source != "" && len(stack) > 0 {
		current := stack[len(stack)-1]
		if current != "template" && current != "svg" {
			i := strings.Index(source, "</")
			if i < 0 {
				return ""
			}
			source = source[i:]
			if !webRawClosing(source, current) {
				source = source[2:]
				continue
			}
		}
		i := strings.IndexByte(source, '<')
		if i < 0 {
			return ""
		}
		source = source[i:]
		tag, n := scanWebTag(source)
		if n == 0 {
			source = source[1:]
			continue
		}
		source = source[n:]
		if tag.closing && tag.name == current {
			stack = stack[:len(stack)-1]
		} else if webHiddenTag(tag.name) && !tag.closing && !tag.selfClosing {
			stack = append(stack, tag.name)
		}
	}
	return source
}

// In raw text, quotes and attributes on unrelated tag-like strings have no
// meaning. Check the closing name and its delimiter before parsing a tag.
func webRawClosing(source, name string) bool {
	end := 2 + len(name)
	if len(source) <= end || !strings.EqualFold(source[2:end], name) {
		return false
	}
	return strings.ContainsRune(" \t\r\n\f/>", rune(source[end]))
}

func webLink(href string, base *url.URL) string {
	if href == "" {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return ""
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.String()
}

type webTextWriter struct {
	text             strings.Builder
	space            bool
	breaks, trailing int
}

func (w *webTextWriter) write(s string, pre bool) {
	if s == "" {
		return
	}
	if pre {
		w.flush()
		w.text.WriteString(s)
		w.trailing = len(s) - len(strings.TrimRight(s, "\n"))
		return
	}
	for _, c := range s {
		if unicode.IsSpace(c) {
			w.space = true
			continue
		}
		w.flush()
		w.text.WriteRune(c)
		w.trailing = 0
	}
}

func (w *webTextWriter) flush() {
	if w.text.Len() > 0 {
		if w.breaks > 0 {
			w.text.WriteString(strings.Repeat("\n", max(0, w.breaks-w.trailing)))
			w.trailing = max(w.trailing, w.breaks)
		} else if w.space && w.trailing == 0 {
			w.text.WriteByte(' ')
		}
	}
	w.breaks, w.space = 0, false
}

func (w *webTextWriter) tag(tag webTag) {
	if len(tag.name) == 2 && tag.name[0] == 'h' && tag.name[1] >= '1' && tag.name[1] <= '6' {
		w.breaks = max(w.breaks, 1)
		if !tag.closing {
			w.write(strings.Repeat("#", int(tag.name[1]-'0'))+" ", false)
		}
		return
	}
	switch tag.name {
	case "br":
		if !tag.closing {
			w.breaks = min(2, w.breaks+1)
		}
	case "p", "div", "section", "article", "header", "footer", "li", "tr", "pre", "blockquote", "table":
		w.breaks = max(w.breaks, 1)
		if tag.name == "li" && !tag.closing {
			w.write("- ", false)
		}
	}
}
