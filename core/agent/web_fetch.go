package agent

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/almightie0214/igor-theora/core/codex"
)

// WebAccess supplies the connection boundary; nil functions use the OS network.
type WebAccess struct {
	Cache   string
	Flight  *WebFlight
	Resolve func(context.Context, string) ([]netip.Addr, error)
	Dial    func(context.Context, string, string) (net.Conn, error)
}

var errWebDenied = errors.New("web access denied")

const webBodyLimit = 2 * 1024 * 1024

type webPage struct {
	final, mediaType string
	body             []byte
}

func checkURL(raw string) (*url.URL, error) {
	u, err := checkURLFormat(raw)
	if err != nil {
		return nil, err
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && privateWebIP(ip) {
		return nil, fmt.Errorf("%w: non-public IP", errWebDenied)
	}
	u.Fragment, u.RawFragment = "", ""
	return u, nil
}

// Browser URLs share syntax and secret checks; its proxy owns the IP policy.
func checkURLFormat(raw string) (*url.URL, error) {
	if len(raw) > 512 {
		return nil, fmt.Errorf("%w: URL exceeds 512 bytes", errWebDenied)
	}
	u, err := url.Parse(raw)
	if err != nil || u == nil {
		return nil, fmt.Errorf("%w: invalid URL", errWebDenied)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, fmt.Errorf("%w: require http(s), host and no user information", errWebDenied)
	}
	forms, err := urlForms(raw, u)
	if err != nil {
		return nil, err
	}
	for _, form := range forms {
		if strings.ContainsFunc(form, unicode.IsControl) {
			return nil, fmt.Errorf("%w: control character", errWebDenied)
		}
		// Pattern matching is case insensitive, including provider key prefixes.
		lower := strings.ToLower(form)
		if codex.Redact(lower) != lower {
			return nil, fmt.Errorf("%w: secret pattern in URL", errWebDenied)
		}
	}
	return u, nil
}

func urlForms(raw string, u *url.URL) ([]string, error) {
	forms := []string{raw, u.Hostname(), u.Path}
	for _, decode := range []func(string) (string, error){url.QueryUnescape, url.PathUnescape} {
		value := raw
		for n := 0; ; n++ {
			next, err := decode(value)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid percent encoding", errWebDenied)
			}
			if next == value {
				break
			}
			if n == 3 {
				return nil, fmt.Errorf("%w: excessive URL encoding", errWebDenied)
			}
			forms = append(forms, next)
			value = next
		}
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid query", errWebDenied)
	}
	for key, values := range query {
		forms = append(forms, key)
		for _, value := range values {
			forms = append(forms, value, key+"="+value)
		}
	}
	return forms, nil
}

func privateWebIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	for _, block := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4"} {
		if netip.MustParsePrefix(block).Contains(ip) {
			return true
		}
	}
	if netip.MustParsePrefix("64:ff9b::/96").Contains(ip) {
		bytes := ip.As16()
		return privateWebIP(netip.AddrFrom4([4]byte(bytes[12:16])))
	}
	return ip.IsLoopback()
}

func webDial(access WebAccess) func(context.Context, string, string) (net.Conn, error) {
	resolve := access.Resolve
	if resolve == nil {
		resolve = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	dial := access.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := resolve(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, errors.New("DNS returned no addresses")
		}
		for _, ip := range ips {
			if privateWebIP(ip) {
				return nil, fmt.Errorf("%w: DNS includes non-public IP", errWebDenied)
			}
		}
		return dial(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}
}

type webTransport struct{ *http.Transport }

func (t webTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.Transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case 301, 302, 303, 307, 308:
		// Client parses Location before CheckRedirect; malformed URLs must also
		// be policy denials rather than bypassing that callback as HTTP errors.
		if _, err := url.Parse(resp.Header.Get("Location")); err != nil {
			resp.Body.Close()
			return nil, fmt.Errorf("%w: invalid redirect URL", errWebDenied)
		}
	}
	return resp, nil
}

// fetchPage receives a URL already validated by checkURL.
func fetchPage(ctx context.Context, clock Clock, access WebAccess, u *url.URL) (webPage, error) {
	ctx, cancel := clock.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// A fresh connection for each hop also rechecks DNS on same-host redirects.
	// Keep the wire Content-Length until it is validated, before decoding gzip.
	transport := &http.Transport{DialContext: webDial(access), DisableKeepAlives: true, DisableCompression: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: webTransport{transport}, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		checked, err := checkURL(req.URL.String())
		if err != nil {
			return err
		}
		if len(via) > 5 {
			return errors.New("more than 5 redirects")
		}
		req.URL = checked
		// net/http otherwise adds Referer, which is not part of our fixed headers.
		req.Header.Del("Referer")
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return webPage{}, err
	}
	req.Header.Set("User-Agent", "Theora-read_url/1")
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("Accept", "text/html, application/xhtml+xml, text/plain, application/json, application/xml, text/*;q=0.9")
	resp, err := client.Do(req)
	if err != nil {
		return webPage{}, err
	}
	defer resp.Body.Close()
	mediaType, charset, err := webResponseType(resp)
	if err != nil {
		return webPage{}, err
	}
	var reader io.Reader = resp.Body
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		decoded, err := gzip.NewReader(resp.Body)
		if err != nil {
			return webPage{}, err
		}
		defer decoded.Close()
		reader = decoded
	}
	body, err := io.ReadAll(io.LimitReader(reader, webBodyLimit+1))
	if err != nil {
		return webPage{}, err
	}
	if len(body) > webBodyLimit {
		return webPage{}, errors.New("response exceeds 2 MiB")
	}
	if err := ctx.Err(); err != nil {
		return webPage{}, err
	}
	if charset == "" {
		body = []byte(strings.ToValidUTF8(string(body), "\uFFFD"))
	}
	return webPage{final: resp.Request.URL.String(), mediaType: mediaType, body: body}, nil
}

func webResponseType(resp *http.Response) (string, string, error) {
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	mediaType, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil {
		return "", "", fmt.Errorf("invalid Content-Type: %w", err)
	}
	if !strings.HasPrefix(mediaType, "text/") && mediaType != "application/xhtml+xml" && mediaType != "application/json" && mediaType != "application/xml" {
		return "", "", fmt.Errorf("unsupported Content-Type: %s", mediaType)
	}
	charset := strings.ToLower(params["charset"])
	if charset != "" && charset != "utf-8" && charset != "us-ascii" {
		return "", "", fmt.Errorf("unsupported charset: %s", charset)
	}
	if resp.ContentLength > webBodyLimit {
		return "", "", errors.New("Content-Length exceeds 2 MiB")
	}
	return mediaType, charset, nil
}
