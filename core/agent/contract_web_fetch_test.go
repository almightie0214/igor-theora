package agent

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWebFetch(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"URL policy", checkWebURL},
		{"IP policy", checkWebIPs},
		{"connections", checkWebConnections},
		{"redirects", checkWebRedirects},
		{"response", checkWebResponses},
		{"early rejection", checkWebEarlyRejection},
		{"timeout", checkWebTimeout},
		{"connection timeout", checkWebConnectTimeout},
		{"default network", checkWebDefaultNetwork},
	} {
		t.Run(tc.name, tc.run)
	}
}

// webTestServer serves HTTP over in-memory pipes while retaining the actual
// checked dial addresses and wire requests for subsequent Task tests.
type webTestServer struct {
	mu        sync.Mutex
	addresses []string
	requests  []*http.Request
	serve     func(net.Conn, *http.Request)
	conns     []net.Conn
	workers   sync.WaitGroup
}

func newWebTestServer(t *testing.T, serve func(net.Conn, *http.Request)) *webTestServer {
	t.Helper()
	s := &webTestServer{serve: serve}
	t.Cleanup(func() {
		s.mu.Lock()
		for _, c := range s.conns {
			_ = c.Close()
		}
		s.mu.Unlock()
		s.workers.Wait()
	})
	return s
}

func (s *webTestServer) access(resolve func(context.Context, string) ([]netip.Addr, error)) WebAccess {
	if resolve == nil {
		resolve = func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		}
	}
	return WebAccess{Resolve: resolve, Dial: func(_ context.Context, network, address string) (net.Conn, error) {
		client, server := net.Pipe()
		s.mu.Lock()
		s.addresses = append(s.addresses, network+" "+address)
		s.conns = append(s.conns, client, server)
		s.workers.Add(1)
		s.mu.Unlock()
		go func() {
			defer s.workers.Done()
			defer server.Close()
			req, err := http.ReadRequest(bufio.NewReader(server))
			if err != nil {
				return
			}
			s.mu.Lock()
			s.requests = append(s.requests, req)
			s.mu.Unlock()
			s.serve(server, req)
		}()
		return client, nil
	}}
}

func (s *webTestServer) snapshot() ([]string, []*http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.addresses...), append([]*http.Request(nil), s.requests...)
}

func webTestURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func webTestFetch(t *testing.T, access WebAccess, raw string) (webPage, error) {
	t.Helper()
	u, err := checkURL(raw)
	if err != nil {
		return webPage{}, err
	}
	return fetchPage(loopContext(t), &fixedClock{}, access, u)
}

func webTestResponse(status int, kind, body string) func(net.Conn, *http.Request) {
	return func(c net.Conn, _ *http.Request) {
		_, _ = fmt.Fprintf(c, "HTTP/1.1 %d Status\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n%s", status, kind, len(body), body)
	}
}

func checkWebURL(t *testing.T) {
	for _, raw := range []string{
		"ftp://pub.test/a", "file:///tmp/a", "https://user:pw@pub.test/", "https://user@pub.test/",
		"https://pub.test/" + strings.Repeat("a", 513-len("https://pub.test/")),
		"https://pub.test/한" + strings.Repeat("a", 493),
		"https://pub.test/\n", "https://pub.test/%00", "https://pub.test/%7f", "https://pub.test/%C2%85",
		"https://pub.test/%zz", "https://pub.test/?x=%zz", "https://pub.test/%25252561",
		"https://pub.test/?access_token=x", "https://pub.test/?ACCESS_TOKEN=x",
		"https://pub.test/?access%5Ftoken=x", "https://pub.test/?access%255Ftoken=x",
		"https://pub.test/Bearer%20abc", "https://pub.test/?x=Bearer+abc",
		"https://pub.test/?x=api_key%3Dx", "https://pub.test/SK-ANT-abc", "https://pub.test/?a=b;c=d",
	} {
		t.Run(raw, func(t *testing.T) {
			if _, err := checkURL(raw); !errors.Is(err, errWebDenied) {
				t.Fatalf("URL accepted or wrong error: %v", err)
			}
		})
	}
	for _, raw := range []string{
		"https://pub.test/a?q=hello#fragment", "http://pub.test/%252561", "https://pub.test/?q=hello+world",
		"https://pub.test/" + strings.Repeat("한", 160),
		"https://pub.test/" + strings.Repeat("a", 512-len("https://pub.test/")),
	} {
		u, err := checkURL(raw)
		want := webTestURL(t, raw)
		want.Fragment, want.RawFragment = "", ""
		if err != nil || u.String() != want.String() {
			t.Fatalf("URL=%v error=%v want=%s", u, err, want)
		}
	}
}

func checkWebIPs(t *testing.T) {
	for _, ip := range []string{
		"127.0.0.1", "::1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.1.1", "fe80::1", "fc00::1",
		"100.64.0.1", "0.0.0.0", "::", "::ffff:127.0.0.1", "64:ff9b::7f00:1", "224.0.0.1", "ff02::1",
		"0.1.2.3", "192.0.0.8", "198.18.0.1", "240.0.0.1", "255.255.255.255", "64:ff9b::a01:203",
	} {
		t.Run(ip, func(t *testing.T) {
			calls := 0
			access := WebAccess{Dial: func(context.Context, string, string) (net.Conn, error) {
				calls++
				return nil, errors.New("unexpected dial")
			}}
			_, err := webTestFetch(t, access, "http://"+net.JoinHostPort(ip, "80")+"/")
			if !errors.Is(err, errWebDenied) || calls != 0 {
				t.Fatalf("err=%v dial=%d", err, calls)
			}
		})
	}
	for _, ip := range []string{"93.184.216.34", "2606:2800::1", "64:ff9b::5db8:d822"} {
		if _, err := checkURL("https://" + net.JoinHostPort(ip, "443")); err != nil {
			t.Fatal(err)
		}
	}
}

func checkWebConnections(t *testing.T) {
	for _, ips := range [][]string{{"127.0.0.1"}, {"93.184.216.34", "10.1.2.3"}, {"93.184.216.34"}, {"2606:2800::1"}} {
		t.Run(strings.Join(ips, ","), func(t *testing.T) {
			s := newWebTestServer(t, webTestResponse(200, "text/plain", "hello"))
			resolves := 0
			access := s.access(func(_ context.Context, host string) ([]netip.Addr, error) {
				resolves++
				if host != "pub.test" {
					return nil, errors.New("wrong host")
				}
				var out []netip.Addr
				for _, ip := range ips {
					out = append(out, netip.MustParseAddr(ip))
				}
				return out, nil
			})
			page, err := webTestFetch(t, access, "http://pub.test:8080/a#fragment")
			addresses, requests := s.snapshot()
			if len(ips) > 1 || ips[0] == "127.0.0.1" {
				if !errors.Is(err, errWebDenied) || len(addresses) != 0 {
					t.Fatalf("err=%v dial=%v", err, addresses)
				}
				return
			}
			if err != nil || string(page.body) != "hello" || page.final != "http://pub.test:8080/a" || resolves != 1 {
				t.Fatalf("page=%+v err=%v resolves=%d", page, err, resolves)
			}
			if !reflect.DeepEqual(addresses, []string{"tcp " + net.JoinHostPort(ips[0], "8080")}) || len(requests) != 1 {
				t.Fatalf("dial=%v requests=%d", addresses, len(requests))
			}
			checkWebRequest(t, requests[0])
		})
	}
	for _, resolveErr := range []error{nil, errors.New("DNS unavailable")} {
		access := WebAccess{Resolve: func(context.Context, string) ([]netip.Addr, error) { return nil, resolveErr }}
		if _, err := webTestFetch(t, access, "http://pub.test/"); err == nil || errors.Is(err, errWebDenied) {
			t.Fatalf("DNS failure lost: %v", err)
		}
	}
}

func checkWebRequest(t *testing.T, req *http.Request) {
	t.Helper()
	if req.Method != "GET" || req.Host == "" || req.Header.Get("User-Agent") != "Theora-read_url/1" || req.Header.Get("Accept") == "" {
		t.Errorf("unexpected request: %+v", req)
	}
	for _, name := range []string{"Cookie", "Authorization", "Proxy-Authorization", "Referer"} {
		if req.Header.Get(name) != "" {
			t.Errorf("unexpected %s header", name)
		}
	}
}

func checkWebRedirects(t *testing.T) {
	for _, tc := range []struct {
		name, location  string
		private, denied bool
		wantDials       int
	}{
		{"private target", "http://pub2.test/", true, true, 1},
		{"secret target", "https://pub2.test/?access%5Ftoken=x", false, true, 1},
		{"invalid scheme", "ftp://pub2.test/", false, true, 1},
		{"malformed URL", "http://pub2.test/%zz", false, true, 1},
		{"too many", "/again", false, false, 6},
		{"success", "http://pub2.test/final#fragment", false, false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newWebTestServer(t, func(c net.Conn, r *http.Request) {
				if r.Host == "pub2.test" {
					webTestResponse(200, "text/plain", "final")(c, r)
					return
				}
				_, _ = fmt.Fprintf(c, "HTTP/1.1 302 Found\r\nLocation: %s\r\nContent-Length: 0\r\n\r\n", tc.location)
			})
			access := s.access(func(_ context.Context, host string) ([]netip.Addr, error) {
				if host == "pub2.test" && tc.private {
					return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
				}
				return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
			})
			page, err := webTestFetch(t, access, "http://pub.test/")
			addresses, requests := s.snapshot()
			if tc.name == "success" {
				if err != nil || page.final != "http://pub2.test/final" || string(page.body) != "final" {
					t.Fatalf("page=%+v err=%v", page, err)
				}
			} else if err == nil || errors.Is(err, errWebDenied) != tc.denied {
				t.Fatalf("wrong error: %v", err)
			}
			if len(addresses) != tc.wantDials {
				t.Fatalf("dial=%v want=%d", addresses, tc.wantDials)
			}
			for _, req := range requests {
				checkWebRequest(t, req)
			}
		})
	}
}

func checkWebResponses(t *testing.T) {
	for _, tc := range []struct {
		name, kind, body string
		status           int
		wantErr          string
	}{
		{"plain", "text/plain", "hello", 200, ""},
		{"json", "application/json", "{}", 200, ""},
		{"html", "text/html", "<p>hello</p>", 200, ""},
		{"xhtml", "application/xhtml+xml", "<p/>", 200, ""},
		{"xml", "application/xml", "<p/>", 200, ""},
		{"ascii", "text/plain; charset=US-ASCII", "hello", 200, ""},
		{"utf8", "text/plain; charset=UTF-8", "안녕", 200, ""},
		{"boundary", "text/plain", strings.Repeat("x", webBodyLimit), 200, ""},
		{"oversized", "text/plain", strings.Repeat("x", webBodyLimit+1), 200, "2 MiB"},
		{"not found", "text/plain", "missing", 404, "404"},
		{"pdf", "application/pdf", "pdf", 200, "Content-Type"},
		{"charset", "text/html; charset=euc-kr", "html", 200, "charset"},
		{"bad type", "text/plain; charset=", "html", 200, "Content-Type"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newWebTestServer(t, webTestResponse(tc.status, tc.kind, tc.body))
			page, err := webTestFetch(t, s.access(nil), "http://pub.test/")
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || errors.Is(err, errWebDenied) {
					t.Fatalf("wrong error: %v", err)
				}
				return
			}
			kind, _, _ := strings.Cut(tc.kind, ";")
			if err != nil || string(page.body) != tc.body || page.mediaType != kind {
				t.Fatalf("bytes=%d type=%s err=%v", len(page.body), page.mediaType, err)
			}
		})
	}
	checkWebStreamBodies(t)
}

func checkWebStreamBodies(t *testing.T) {
	for _, mode := range []string{"chunked oversize", "gzip", "gzip boundary", "gzip oversize", "invalid UTF8", "truncated"} {
		t.Run(mode, func(t *testing.T) {
			gzipBody := "hello"
			if mode == "gzip boundary" {
				gzipBody = strings.Repeat("x", webBodyLimit)
			} else if mode == "gzip oversize" {
				gzipBody = strings.Repeat("x", webBodyLimit+1)
			}
			s := newWebTestServer(t, func(c net.Conn, _ *http.Request) {
				switch mode {
				case "chunked oversize":
					_, _ = fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nTransfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n0\r\n\r\n", webBodyLimit+1, strings.Repeat("x", webBodyLimit+1))
				case "gzip", "gzip boundary", "gzip oversize":
					var compressed bytes.Buffer
					w := gzip.NewWriter(&compressed)
					_, _ = io.WriteString(w, gzipBody)
					_ = w.Close()
					_, _ = fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\n\r\n", compressed.Len())
					_, _ = c.Write(compressed.Bytes())
				case "invalid UTF8":
					webTestResponse(200, "text/plain", "a\xffb")(c, nil)
				case "truncated":
					_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 100\r\n\r\na")
				}
			})
			page, err := webTestFetch(t, s.access(nil), "http://pub.test/")
			if mode == "invalid UTF8" {
				if err != nil || string(page.body) != "a\uFFFDb" {
					t.Fatalf("body=%q err=%v", page.body, err)
				}
			} else if mode == "gzip" || mode == "gzip boundary" {
				if err != nil || string(page.body) != gzipBody {
					t.Fatalf("gzip bytes=%d err=%v", len(page.body), err)
				}
			} else if err == nil || errors.Is(err, errWebDenied) {
				t.Fatalf("wrong error: %v", err)
			} else if strings.HasSuffix(mode, "oversize") && !strings.Contains(err.Error(), "2 MiB") {
				t.Fatalf("expected size rejection, got %v", err)
			}
		})
	}
}

func checkWebEarlyRejection(t *testing.T) {
	for _, tc := range []struct {
		headers, wantErr string
	}{
		{"Content-Type: application/pdf\r\nContent-Length: 1", "Content-Type"},
		{fmt.Sprintf("Content-Type: text/plain\r\nContent-Length: %d", webBodyLimit+1), "Content-Length"},
		{fmt.Sprintf("Content-Type: text/plain\r\nContent-Encoding: gzip\r\nContent-Length: %d", webBodyLimit+1), "Content-Length"},
	} {
		t.Run(tc.headers, func(t *testing.T) {
			bodyWrite := make(chan int, 1)
			s := newWebTestServer(t, func(c net.Conn, _ *http.Request) {
				_, _ = fmt.Fprintf(c, "HTTP/1.1 200 OK\r\n%s\r\n\r\n", tc.headers)
				n, _ := io.WriteString(c, "x")
				bodyWrite <- n
			})
			_, err := webTestFetch(t, s.access(nil), "http://pub.test/")
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected %s rejection, got %v", tc.wantErr, err)
			}
			select {
			case n := <-bodyWrite:
				if n != 0 {
					t.Fatalf("read %d body bytes before rejection", n)
				}
			case <-loopContext(t).Done():
				t.Fatal("body writer not released")
			}
		})
	}
}

func checkWebTimeout(t *testing.T) {
	ctx := loopContext(t)
	clock := &toolClock{armed: make(chan toolAlarm, 1)}
	headersSent := make(chan struct{})
	s := newWebTestServer(t, func(c net.Conn, _ *http.Request) {
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 100\r\n\r\na")
		close(headersSent)
		var b [1]byte
		_, _ = c.Read(b[:])
	})
	result := make(chan error, 1)
	u := webTestURL(t, "http://pub.test/")
	go func() {
		_, err := fetchPage(ctx, clock, s.access(nil), u)
		result <- err
	}()
	alarm, err := clock.next(ctx)
	if err != nil || alarm.at.Sub(clock.Now()) != 20*time.Second {
		t.Fatalf("timeout=%v err=%v", alarm.at, err)
	}
	select {
	case <-headersSent:
	case <-ctx.Done():
		t.Fatal("server did not begin body")
	}
	clock.advance(19 * time.Second)
	select {
	case err := <-result:
		t.Fatalf("ended before 20 seconds: %v", err)
	default:
	}
	clock.advance(time.Second)
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) || errors.Is(err, errWebDenied) {
			t.Fatalf("timeout did not cancel body: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("fetch did not end on timeout")
	}
}

func checkWebConnectTimeout(t *testing.T) {
	for _, stage := range []string{"resolve", "dial"} {
		t.Run(stage, func(t *testing.T) {
			ctx := loopContext(t)
			clock := &toolClock{armed: make(chan toolAlarm, 1)}
			entered, stopped := make(chan struct{}), make(chan struct{})
			block := func(ctx context.Context) error {
				close(entered)
				<-ctx.Done()
				close(stopped)
				return ctx.Err()
			}
			access := WebAccess{
				Resolve: func(ctx context.Context, _ string) ([]netip.Addr, error) {
					if stage == "resolve" {
						return nil, block(ctx)
					}
					return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
				},
				Dial: func(ctx context.Context, _, _ string) (net.Conn, error) { return nil, block(ctx) },
			}
			result := make(chan error, 1)
			u := webTestURL(t, "http://pub.test/")
			go func() {
				_, err := fetchPage(ctx, clock, access, u)
				result <- err
			}()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("connection did not start")
			}
			clock.advance(20 * time.Second)
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("connection timeout error=%v", err)
				}
			case <-ctx.Done():
				t.Fatal("connection did not time out")
			}
			select {
			case <-stopped:
			case <-ctx.Done():
				t.Fatal("connection callback was not canceled")
			}
		})
	}
}

func checkWebDefaultNetwork(t *testing.T) {
	var requests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer s.Close()
	for _, raw := range []string{s.URL, strings.Replace(s.URL, "127.0.0.1", "localhost", 1)} {
		_, err := webTestFetch(t, WebAccess{}, raw)
		if !errors.Is(err, errWebDenied) {
			t.Fatalf("default connection not denied: %v", err)
		}
	}
	if requests.Load() != 0 {
		t.Fatalf("private server received %d requests", requests.Load())
	}
}
