package conversation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"golang.org/x/net/html"
)

func site(u *url.URL) (host, domain string, err error) {
	if (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return "", "", lang.Errorf("인증 정보 없는 HTTP 또는 HTTPS 주소가 필요함")
	}
	host, err = permission.NormalizeHost(u.Hostname())
	if err != nil {
		return "", "", err
	}
	return host, permission.Site(host), nil
}

type webPage struct {
	live            *live
	host, site      string
	request, source string
	text            []rune
	pdf, name       string // the file that keeps a PDF which the address gives instead of a text, and what the PDF is called
	read            *reading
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

// fetch gives a part of a text, or pages of a PDF.
func (p *webPage) fetch(ctx context.Context, raw json.RawMessage) (out session.ToolResult, err error) {
	var args struct {
		URL    string
		Offset int
		First  int `json:"start_page"`
		Last   int `json:"end_page"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return out, err
	}
	u, err := url.Parse(args.URL)
	if err != nil {
		return out, err
	}
	if err = p.check(u); err != nil {
		return out, err
	}
	if args.Offset < 0 {
		return out, lang.Errorf("offset은 0 이상이어야 함")
	}
	if err := p.open(ctx, u, args.URL); err != nil {
		return out, err
	}
	if p.pdf != "" {
		return p.pages(args.First, args.Last)
	}
	if args.First != 0 || args.Last != 0 {
		return out, lang.Errorf("쪽 범위는 PDF에만 쓴다")
	}
	if args.Offset > len(p.text) {
		return out, lang.Errorf("offset이 글 길이를 넘음")
	}
	end := min(len(p.text), args.Offset+30000)
	out.Text = lang.Say("출처 %s\noffset %d..%d / %d\n%s", p.source, args.Offset, end, len(p.text), string(p.text[args.Offset:end]))
	return out, nil
}

// open reads an address unless it was the last one read, which still has to be allowed where it led.
func (p *webPage) open(ctx context.Context, u *url.URL, address string) error {
	if p.request == address && p.source != p.request {
		final, err := url.Parse(p.source)
		if err != nil {
			return err
		}
		return p.check(final)
	}
	if p.request == address || p.source == address {
		return nil
	}
	p.request, p.source = "", "" // What it gives takes the place of the last one, also where it fails.
	source, text, err := p.get(ctx, u)
	if err != nil {
		return err
	}
	p.request, p.source, p.text = address, source, []rune(text)
	p.read.addSource(source)
	return nil
}

// pages gives those of the PDF that is kept, which the worker takes out of it.
func (p *webPage) pages(first, last int) (out session.ToolResult, err error) {
	if first < 0 || last < 0 || last > 0 && last < first {
		return out, lang.Errorf("end_page precedes start_page")
	}
	pages, err := p.live.exec.ReadPages(p.pdf, first, last, session.MaxPDF)
	if err != nil {
		return out, err
	}
	out.Text, out.PDF = session.ShowPages(lang.Say("출처 %s", p.source), p.name, pages)
	return out, nil
}

// keep puts a PDF in the reader's folder while it is read.
func (p *webPage) keep(name string, from io.Reader) (err error) {
	p.pdf, p.name = filepath.Join(p.live.c.Dir, "readers", "page.pdf"), name
	file, err := os.OpenFile(p.pdf, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(file, io.LimitReader(from, sandbox.MaxPDFFile+1))
	if err == nil && n > sandbox.MaxPDFFile {
		err = lang.Errorf("PDF 파일이 %d MiB를 넘음", sandbox.MaxPDFFile>>20)
	}
	return errors.Join(err, file.Close())
}

// drop removes the PDF that keep put there.
func (p *webPage) drop() error {
	if p.pdf == "" {
		return nil
	}
	defer func() { p.pdf = "" }()
	return fileio.RemoveAll(p.pdf)
}

const fetchLimit = 4 << 20
const fetchStall = 30 * time.Second

// get reads what an address gives: a PDF into a file, anything else as its text.
func (p *webPage) get(ctx context.Context, u *url.URL) (source, text string, err error) {
	if err := p.drop(); err != nil {
		return "", "", err
	}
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
	source, rest := resp.Request.URL.String(), progressBody{resp.Body, timer}
	body, err := io.ReadAll(io.LimitReader(rest, fetchLimit+1))
	if err != nil {
		return "", "", err
	}
	if fileio.IsPDF(body) {
		return source, "", p.keep(pdfName(resp.Request.URL), io.MultiReader(bytes.NewReader(body), rest))
	}
	if len(body) > fetchLimit {
		return "", "", lang.Errorf("웹 응답이 4 MiB를 넘음")
	}
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(body)
	}
	kind, _, _ := mime.ParseMediaType(contentType)
	switch {
	case kind == "text/html":
		text, err = htmlText(body, resp.Request.URL)
	case strings.HasPrefix(kind, "text/"), kind == "application/json", strings.HasSuffix(kind, "+json"):
		text = string(body)
	default:
		err = lang.Errorf("글, JSON, PDF 응답만 읽을 수 있음")
	}
	return source, text, err
}

// pdfName names a PDF by its address. Providers tell a file's kind also by its name.
func pdfName(u *url.URL) string {
	name := fileName(u.Path)
	if !strings.EqualFold(path.Ext(name), pdfExt) {
		name += pdfExt
	}
	return name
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
