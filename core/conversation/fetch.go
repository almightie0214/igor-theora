package conversation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"golang.org/x/net/html"
	"golang.org/x/net/publicsuffix"
)

func site(u *url.URL) (host, domain string, err error) {
	if (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return "", "", lang.Errorf("인증 정보 없는 HTTP 또는 HTTPS 주소가 필요함")
	}
	host, err = permission.NormalizeHost(u.Hostname())
	if err != nil {
		return "", "", err
	}
	if net.ParseIP(host) != nil {
		return host, host, nil
	}
	domain, err = publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return host, host, nil
	}
	return host, domain, nil
}

type webPage struct {
	live            *live
	host, site      string
	request, source string
	text            []rune
	sources         map[string]bool
}

func (p *webPage) check(u *url.URL) error {
	host, domain, err := site(u)
	if err != nil {
		return err
	}
	if domain != p.site {
		return lang.Errorf("처음 주소와 다른 사이트")
	}
	d, err := p.live.decision(Pending{Action: "web", Target: host}, p.live.currentMode())
	if err != nil {
		return err
	}
	if d.Effect == "deny" {
		return lang.Errorf("웹 권한 규칙으로 거부됨")
	}
	if d.Effect == "ask" && !permission.HostWithin(host, p.host) {
		return lang.Errorf("승인한 호스트 범위 밖의 주소")
	}
	return nil
}

func (p *webPage) fetch(ctx context.Context, raw json.RawMessage) (string, error) {
	var args struct {
		URL    string
		Offset int
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", err
	}
	u, err := url.Parse(args.URL)
	if err != nil {
		return "", err
	}
	if err = p.check(u); err != nil {
		return "", err
	}
	if args.Offset < 0 {
		return "", lang.Errorf("offset은 0 이상이어야 함")
	}
	if p.request == args.URL && p.source != p.request {
		final, err := url.Parse(p.source)
		if err != nil {
			return "", err
		}
		if err := p.check(final); err != nil {
			return "", err
		}
	}
	if p.request != args.URL && p.source != args.URL {
		source, text, err := p.get(ctx, u)
		if err != nil {
			return "", err
		}
		p.request, p.source, p.text = args.URL, source, []rune(text)
		p.sources[source] = true
	}
	if args.Offset > len(p.text) {
		return "", lang.Errorf("offset이 글 길이를 넘음")
	}
	end := min(len(p.text), args.Offset+30000)
	return fmt.Sprintf("출처 %s\noffset %d..%d / %d\n%s", p.source, args.Offset, end, len(p.text), string(p.text[args.Offset:end])), nil
}

const fetchLimit = 4 << 20
const fetchStall = 30 * time.Second

func (p *webPage) get(ctx context.Context, u *url.URL) (string, string, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(fetchStall, func() { cancel(lang.Errorf("웹 응답이 30초 동안 진행되지 않음")) })
	defer timer.Stop()
	client := http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return lang.Errorf("리다이렉트가 너무 많음")
		}
		return p.check(req.URL)
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	timer.Reset(fetchStall)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", lang.Errorf("웹 응답 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(progressBody{resp.Body, timer}, fetchLimit+1))
	if err != nil {
		return "", "", err
	}
	if len(body) > fetchLimit {
		return "", "", lang.Errorf("웹 응답이 4 MiB를 넘음")
	}
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(body)
	}
	kind, _, _ := mime.ParseMediaType(contentType)
	var text string
	switch {
	case kind == "text/html":
		text, err = htmlText(body, resp.Request.URL)
	case strings.HasPrefix(kind, "text/"), kind == "application/json", strings.HasSuffix(kind, "+json"):
		text = string(body)
	default:
		err = lang.Errorf("글이나 JSON 응답이 필요함")
	}
	return resp.Request.URL.String(), text, err
}

type progressBody struct {
	io.Reader
	timer *time.Timer
}

func (r progressBody) Read(buf []byte) (int, error) {
	n, err := r.Reader.Read(buf)
	if n > 0 {
		r.timer.Reset(fetchStall)
	}
	return n, err
}

func linkAddress(n *html.Node, base *url.URL) *url.URL {
	for _, a := range n.Attr {
		if a.Key != "href" {
			continue
		}
		u, err := base.Parse(a.Val)
		if err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			return u
		}
		break
	}
	return nil
}

func htmlText(body []byte, base *url.URL) (string, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && n.Data == "base" {
			if u := linkAddress(n, base); u != nil {
				base = u
				break
			}
		}
	}
	var out strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		// Absolute links can repeat a long base URL many times.
		if out.Len() > fetchLimit {
			return
		}
		if n.Type == html.TextNode {
			out.WriteString(n.Data)
			return
		}
		if n.Type != html.ElementNode && n.Type != html.DocumentNode {
			return
		}
		switch n.Data {
		case "script", "style", "noscript":
			return
		case "br", "p", "div", "section", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6", "title":
			out.WriteByte('\n')
		}
		var link *url.URL
		if n.Data == "a" {
			link = linkAddress(n, base)
		}
		if link != nil {
			out.WriteByte('[')
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if link != nil {
			fmt.Fprintf(&out, "](%s)", link)
		}
		switch n.Data {
		case "p", "div", "section", "li", "tr", "title", "h1", "h2", "h3", "h4", "h5", "h6":
			out.WriteByte('\n')
		}
	}
	walk(doc)
	if out.Len() > fetchLimit {
		return "", lang.Errorf("추출한 글이 4 MiB를 넘음")
	}
	var lines []string
	for line := range strings.SplitSeq(out.String(), "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n"), nil
}
