package agent

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestBrowserProxy(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"HTTP", checkBrowserProxyHTTP},
		{"early response", checkBrowserProxyEarlyResponses},
		{"tunnels", checkBrowserProxyTunnels},
		{"IP policy", checkBrowserProxyIPs},
		{"errors", checkBrowserProxyErrors},
		{"close", checkBrowserProxyClose},
		{"cancel connection", checkBrowserProxyCancel},
	} {
		t.Run(tc.name, tc.run)
	}
}

// The injected dial records the checked destination but only opens in-memory
// pipes. The browser side uses the real 127.0.0.1 proxy listener.
func proxyTestAccess(t *testing.T, ips []string, serve func(net.Conn)) (WebAccess, <-chan string) {
	t.Helper()
	var mu sync.Mutex
	var conns []net.Conn
	var workers sync.WaitGroup
	addresses := make(chan string, 16)
	t.Cleanup(func() {
		mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
		workers.Wait()
	})
	access := WebAccess{
		Resolve: func(context.Context, string) ([]netip.Addr, error) {
			var out []netip.Addr
			for _, ip := range ips {
				out = append(out, netip.MustParseAddr(ip))
			}
			return out, nil
		},
		Dial: func(_ context.Context, network, address string) (net.Conn, error) {
			addresses <- network + " " + address
			client, server := net.Pipe()
			mu.Lock()
			conns = append(conns, client, server)
			workers.Add(1)
			mu.Unlock()
			go func() {
				defer workers.Done()
				defer server.Close()
				serve(server)
			}()
			return client, nil
		},
	}
	return access, addresses
}

func proxyTestStart(t *testing.T, ctx context.Context, access WebAccess) *browserProxy {
	t.Helper()
	p, err := startBrowserProxy(ctx, access)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	return p
}

func proxyTestRequest(t *testing.T, p *browserProxy, raw string) (net.Conn, *bufio.Reader, *http.Response) {
	t.Helper()
	c, err := (&net.Dialer{}).DialContext(loopContext(t), "tcp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if deadline, ok := contractDeadline(t); ok {
		_ = c.SetDeadline(deadline)
	}
	if _, err := io.WriteString(c, raw); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(c)
	resp, err := http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, reader, resp
}

func proxyTestClosed(t *testing.T, reader io.Reader) {
	t.Helper()
	var b [1]byte
	n, err := reader.Read(b[:])
	if n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("connection not closed: bytes=%d err=%v", n, err)
	}
}

func checkBrowserProxyHTTP(t *testing.T) {
	t.Run("100 continue", checkBrowserProxyContinue)
	for _, host := range []string{"public.test", "127.0.0.1", "[::1]", "local.test"} {
		for _, mode := range []string{"GET", "POST length", "POST chunked", "upgrade rejected"} {
			t.Run(host+"/"+mode, func(t *testing.T) {
				checkBrowserProxyRequest(t, host, mode)
			})
		}
	}
}

func checkBrowserProxyContinue(t *testing.T) {
	bodyRead := make(chan string, 1)
	access, _ := proxyTestAccess(t, []string{"93.184.216.34"}, func(c net.Conn) {
		req, err := http.ReadRequest(bufio.NewReader(c))
		if err != nil {
			bodyRead <- err.Error()
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 100 Continue\r\n\r\n")
		body, err := io.ReadAll(req.Body)
		if err != nil {
			bodyRead <- err.Error()
			return
		}
		bodyRead <- string(body)
		webTestResponse(200, "text/plain", "accepted")(c, req)
	})
	p := proxyTestStart(t, loopContext(t), access)
	// The browser waits for 100 Continue before sending any request body.
	c, reader, interim := proxyTestRequest(t, p, "POST http://public.test/upload HTTP/1.1\r\nHost: public.test\r\nContent-Length: 5\r\nExpect: 100-continue\r\n\r\n")
	if interim.StatusCode != 100 {
		t.Fatalf("interim status=%d", interim.StatusCode)
	}
	if _, err := io.WriteString(c, "hello"); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || string(body) != "accepted" {
		t.Fatalf("final response: status=%d body=%q err=%v", resp.StatusCode, body, err)
	}
	if got := awaitSignal(t, bodyRead, "upload after Continue"); got != "hello" {
		t.Fatalf("upstream body=%q", got)
	}
	proxyTestClosed(t, reader)
}

func checkBrowserProxyEarlyResponses(t *testing.T) {
	for _, host := range []string{"public.test", "local.test"} {
		for _, mode := range []string{"length", "chunked"} {
			for _, hold := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s-%s-hold=%v", host, mode, hold), func(t *testing.T) {
					checkBrowserProxyEarlyResponse(t, host, mode, hold)
				})
			}
		}
	}
}

func checkBrowserProxyEarlyResponse(t *testing.T, host, mode string, hold bool) {
	headers := make(chan *http.Request, 1)
	responded := make(chan error, 1)
	release := make(chan struct{})
	defer close(release)
	ip := "93.184.216.34"
	if host == "local.test" {
		ip = "127.0.0.1"
	}
	status := 413
	if mode == "chunked" {
		status = 401
	}
	access, _ := proxyTestAccess(t, []string{ip}, func(c net.Conn) {
		req, err := http.ReadRequest(bufio.NewReader(c))
		if err != nil {
			responded <- err
			return
		}
		headers <- req
		// Do not read or close req.Body: the final response must reach the
		// browser while the request writer is still blocked on the upload.
		_, err = fmt.Fprintf(c, "HTTP/1.1 %d %s\r\nContent-Length: 15\r\n\r\nupload rejected", status, http.StatusText(status))
		responded <- err
		if hold {
			<-release
		}
	})
	p := proxyTestStart(t, loopContext(t), access)
	p.AllowPort(8123)
	framing := "Content-Length: 1048576\r\n"
	prefix := strings.Repeat("x", 1024)
	if mode == "chunked" {
		framing = "Transfer-Encoding: chunked\r\n"
		prefix = "100000\r\n" + prefix
	}
	// The browser starts a large upload but does not finish it before reading
	// the response. No EOF or peer close is needed to make the response progress.
	raw := fmt.Sprintf("POST http://%s:8123/upload HTTP/1.1\r\nHost: %s:8123\r\n%s\r\n%s", host, host, framing, prefix)
	_, reader, resp := proxyTestRequest(t, p, raw)
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status || string(body) != "upload rejected" || !resp.Close {
		t.Fatalf("early response: status=%d body=%q err=%v", resp.StatusCode, body, err)
	}
	req := awaitSignal(t, headers, "upstream request headers")
	if req.Method != "POST" || req.RequestURI != "/upload" {
		t.Fatalf("upstream request: %s %s", req.Method, req.RequestURI)
	}
	if err := awaitSignal(t, responded, "upstream response write"); err != nil {
		t.Fatal(err)
	}
	proxyTestClosed(t, reader)
	closed := make(chan error, 1)
	go func() { closed <- p.Close() }()
	if err := awaitSignal(t, closed, "upload writer join after early response"); err != nil {
		t.Fatal(err)
	}
}

type proxyCapturedRequest struct {
	method, uri, host, body string
	header                  http.Header
	err                     error
}

func checkBrowserProxyRequest(t *testing.T, host, mode string) {
	var captured proxyCapturedRequest
	done := make(chan struct{})
	ip := "93.184.216.34"
	if host != "public.test" {
		ip = "127.0.0.1"
	}
	if host == "[::1]" {
		ip = "::1"
	}
	access, addresses := proxyTestAccess(t, []string{ip}, func(c net.Conn) {
		defer close(done)
		req, err := http.ReadRequest(bufio.NewReader(c))
		if err != nil {
			captured.err = err
			return
		}
		body, err := io.ReadAll(req.Body)
		captured.method, captured.uri, captured.host = req.Method, req.RequestURI, req.Host
		captured.header, captured.body, captured.err = req.Header, string(body), err
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nhello")
	})
	p := proxyTestStart(t, loopContext(t), access)
	p.AllowPort(8123)
	method, body, headers := "GET", "", ""
	if strings.HasPrefix(mode, "POST") {
		method = "POST"
		body, headers = "hello body!", "Content-Length: 11\r\n"
		if mode == "POST chunked" {
			body, headers = "6\r\nhello \r\n5\r\nbody!\r\n0\r\n\r\n", "Transfer-Encoding: chunked\r\n"
		}
	}
	connection := "keep-alive, X-Hop"
	if mode == "upgrade rejected" {
		connection, headers = "Upgrade, X-Hop", "Upgrade: websocket\r\n"
	}
	raw := fmt.Sprintf("%s http://%s:8123/a?q=x HTTP/1.1\r\nHost: %s:8123\r\nConnection: %s\r\nX-Hop: drop\r\nKeep-Alive: timeout=5\r\nProxy-Authorization: secret\r\nProxy-Custom: drop\r\nX-End: retain\r\n%s\r\n%s", method, host, host, connection, headers, body)
	_, reader, resp := proxyTestRequest(t, p, raw)
	out, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || string(out) != "hello" || resp.Proto != "HTTP/1.1" || !resp.Close {
		t.Fatalf("response=%+v body=%q err=%v", resp, out, err)
	}
	proxyTestClosed(t, reader)
	awaitSignal(t, done, "upstream HTTP request")
	checkBrowserProxyCaptured(t, captured, host, mode, method)
	if got := awaitSignal(t, addresses, "checked address"); got != "tcp "+net.JoinHostPort(ip, "8123") {
		t.Fatalf("dial=%s", got)
	}
}

func checkBrowserProxyCaptured(t *testing.T, captured proxyCapturedRequest, host, mode, method string) {
	t.Helper()
	wantBody := ""
	if method == "POST" {
		wantBody = "hello body!"
	}
	if captured.err != nil || captured.method != method || captured.body != wantBody || captured.uri != "/a?q=x" || captured.host != host+":8123" {
		t.Fatalf("upstream=%+v", captured)
	}
	for _, name := range []string{"Proxy-Authorization", "Proxy-Custom", "X-Hop", "Keep-Alive"} {
		if captured.header.Get(name) != "" {
			t.Errorf("hop header retained: %s", name)
		}
	}
	if captured.header.Get("X-End") != "retain" {
		t.Error("end-to-end header removed")
	}
	if mode == "upgrade rejected" && (captured.header.Get("Connection") != "Upgrade" || captured.header.Get("Upgrade") != "websocket") {
		t.Fatalf("upgrade headers lost: %v", captured.header)
	}
}

func checkBrowserProxyTunnels(t *testing.T) {
	for _, host := range []string{"public.test", "127.0.0.1", "[::1]", "local.test"} {
		for _, kind := range []string{"CONNECT", "upgrade"} {
			t.Run(host+"/"+kind, func(t *testing.T) {
				checkBrowserProxyTunnel(t, host, kind)
			})
		}
	}
}

func checkBrowserProxyTunnel(t *testing.T, host, kind string) {
	got := make(chan string, 1)
	ip := "93.184.216.34"
	if host != "public.test" {
		ip = "::1"
	}
	access, addresses := proxyTestAccess(t, []string{ip}, func(c net.Conn) {
		reader := bufio.NewReader(c)
		if kind == "upgrade" {
			req, err := http.ReadRequest(reader)
			if err != nil || req.Header.Get("Connection") != "Upgrade" || req.Header.Get("Upgrade") != "websocket" {
				got <- fmt.Sprintf("bad upgrade: %v %v", req, err)
				return
			}
			_, _ = io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\nfrom-upstream")
		} else {
			_, _ = io.WriteString(c, "from-upstream")
		}
		b := make([]byte, len("from-browser"))
		_, err := io.ReadFull(reader, b)
		if err != nil {
			got <- err.Error()
			return
		}
		got <- string(b)
		// Keep the tunnel live until the browser closes its side.
		_, _ = io.Copy(io.Discard, reader)
	})
	p := proxyTestStart(t, loopContext(t), access)
	p.AllowPort(8123)
	raw, status := proxyTestTunnelRequest(host, kind)
	c, reader, resp := proxyTestRequest(t, p, raw+"from-browser")
	if resp.StatusCode != status {
		t.Fatalf("status=%d want=%d", resp.StatusCode, status)
	}
	b := make([]byte, len("from-upstream"))
	if _, err := io.ReadFull(reader, b); err != nil || string(b) != "from-upstream" {
		t.Fatalf("upstream bytes=%q err=%v", b, err)
	}
	if value := awaitSignal(t, got, "browser tunnel bytes"); value != "from-browser" {
		t.Fatalf("browser bytes=%q", value)
	}
	wantIP := ip
	if host == "127.0.0.1" {
		wantIP = host
	}
	if value := awaitSignal(t, addresses, "tunnel dial"); value != "tcp "+net.JoinHostPort(wantIP, "8123") {
		t.Fatalf("dial=%s", value)
	}
	_ = c.Close()
}

func proxyTestTunnelRequest(host, kind string) (string, int) {
	if kind == "CONNECT" {
		return fmt.Sprintf("CONNECT %s:8123 HTTP/1.1\r\nHost: %s:8123\r\n\r\n", host, host), 200
	}
	return fmt.Sprintf("GET http://%s:8123/socket HTTP/1.1\r\nHost: %s:8123\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n", host, host), 101
}

func checkBrowserProxyIPs(t *testing.T) {
	for _, tc := range []struct {
		host, port string
		ips        []string
		allow      bool
	}{
		{"127.0.0.1", "8123", nil, false},
		{"[::1]", "8123", nil, false},
		{"local.test", "8123", []string{"127.0.0.1", "::1"}, false},
		{"127.0.0.1", "7470", nil, false},
		{"private.test", "8123", []string{"10.1.2.3"}, true},
		{"link.test", "8123", []string{"169.254.1.1"}, true},
		{"mixed.test", "8123", []string{"93.184.216.34", "10.1.2.3"}, true},
		{"mixed.test", "8123", []string{"93.184.216.34", "127.0.0.1"}, true},
	} {
		for _, kind := range []string{"CONNECT", "GET"} {
			t.Run(tc.host+":"+tc.port+"/"+kind, func(t *testing.T) {
				var calls atomic.Int32
				access := WebAccess{
					Resolve: func(context.Context, string) ([]netip.Addr, error) {
						var ips []netip.Addr
						for _, ip := range tc.ips {
							ips = append(ips, netip.MustParseAddr(ip))
						}
						return ips, nil
					},
					Dial: func(context.Context, string, string) (net.Conn, error) {
						calls.Add(1)
						return nil, errors.New("must not dial")
					},
				}
				p := proxyTestStart(t, loopContext(t), access)
				if tc.allow {
					p.AllowPort(8123)
				}
				target := tc.host + ":" + tc.port
				if kind == "GET" {
					target = "http://" + target + "/"
				}
				_, reader, resp := proxyTestRequest(t, p, fmt.Sprintf("%s %s HTTP/1.1\r\nHost: test\r\n\r\n", kind, target))
				if resp.StatusCode != 403 || calls.Load() != 0 {
					t.Fatalf("status=%d dial=%d", resp.StatusCode, calls.Load())
				}
				proxyTestClosed(t, reader)
			})
		}
	}
	checkBrowserProxyRemovePort(t)
}

func checkBrowserProxyRemovePort(t *testing.T) {
	access, addresses := proxyTestAccess(t, []string{"127.0.0.1", "::1"}, func(c net.Conn) {
		req, err := http.ReadRequest(bufio.NewReader(c))
		if err == nil {
			webTestResponse(200, "text/plain", "ok")(c, req)
		}
	})
	p := proxyTestStart(t, loopContext(t), access)
	p.AllowPort(8123)
	raw := "GET http://local.test:8123/ HTTP/1.1\r\nHost: local.test\r\n\r\n"
	_, _, resp := proxyTestRequest(t, p, raw)
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || string(body) != "ok" {
		t.Fatalf("allowed: status=%d body=%s err=%v", resp.StatusCode, body, err)
	}
	if got := awaitSignal(t, addresses, "allowed dial"); got != "tcp 127.0.0.1:8123" {
		t.Fatalf("dial=%s", got)
	}
	p.RemovePort(8123)
	_, _, resp = proxyTestRequest(t, p, raw)
	if resp.StatusCode != 403 {
		t.Fatalf("removed port status=%d", resp.StatusCode)
	}
	select {
	case got := <-addresses:
		t.Fatalf("removed port dialed: %s", got)
	default:
	}
}

func checkBrowserProxyErrors(t *testing.T) {
	for _, raw := range []string{
		"broken\r\n\r\n", "GET / HTTP/1.1\r\nHost: test\r\n\r\n",
		"CONNECT test HTTP/1.1\r\nHost: test\r\n\r\n",
		"CONNECT test:65536 HTTP/1.1\r\nHost: test\r\n\r\n",
		"GET ftp://test/ HTTP/1.1\r\nHost: test\r\n\r\n",
	} {
		t.Run(raw, func(t *testing.T) {
			var calls atomic.Int32
			p := proxyTestStart(t, loopContext(t), WebAccess{Dial: func(context.Context, string, string) (net.Conn, error) {
				calls.Add(1)
				return nil, errors.New("unexpected dial")
			}})
			_, _, resp := proxyTestRequest(t, p, raw)
			if resp.StatusCode != 400 || calls.Load() != 0 {
				t.Fatalf("status=%d dials=%d", resp.StatusCode, calls.Load())
			}
		})
	}
	for _, failure := range []string{"dial", "resolve", "no addresses"} {
		t.Run(failure, func(t *testing.T) {
			access := WebAccess{
				Resolve: func(context.Context, string) ([]netip.Addr, error) {
					switch failure {
					case "resolve":
						return nil, errors.New("DNS failure")
					case "no addresses":
						return nil, nil
					}
					return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
				},
				Dial: func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("dial failed") },
			}
			p := proxyTestStart(t, loopContext(t), access)
			_, reader, resp := proxyTestRequest(t, p, "GET http://public.test/ HTTP/1.1\r\nHost: public.test\r\n\r\n")
			if resp.StatusCode != 502 {
				t.Fatalf("status=%d", resp.StatusCode)
			}
			proxyTestClosed(t, reader)
		})
	}
}

func checkBrowserProxyClose(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancel=%v", canceled), func(t *testing.T) {
			ctx, cancel := context.WithCancel(loopContext(t))
			defer cancel()
			ended := make(chan struct{}, 2)
			access, _ := proxyTestAccess(t, []string{"93.184.216.34"}, func(c net.Conn) {
				defer func() { ended <- struct{}{} }()
				reader := bufio.NewReader(c)
				// CONNECT transmits its marker directly; Upgrade transmits HTTP first.
				b, err := reader.Peek(1)
				if err != nil {
					return
				}
				if b[0] == 'G' {
					if _, err := http.ReadRequest(reader); err != nil {
						return
					}
					_, _ = io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
				}
				_, _ = io.Copy(io.Discard, reader)
			})
			p := proxyTestStart(t, ctx, access)
			var readers []*bufio.Reader
			for _, kind := range []string{"CONNECT", "upgrade"} {
				raw, want := proxyTestTunnelRequest("public.test", kind)
				_, reader, resp := proxyTestRequest(t, p, raw+"marker")
				if resp.StatusCode != want {
					t.Fatalf("status=%d", resp.StatusCode)
				}
				readers = append(readers, reader)
			}
			if canceled {
				cancel()
				// Observe cancellation closing both tunnels before calling Close.
				for _, reader := range readers {
					proxyTestClosed(t, reader)
				}
			}
			closed := make(chan error, 1)
			go func() { closed <- p.Close() }()
			if err := awaitSignal(t, closed, "proxy close and goroutine join"); err != nil {
				t.Fatal(err)
			}
			for _, reader := range readers {
				proxyTestClosed(t, reader)
			}
			awaitSignal(t, ended, "CONNECT peer exit")
			awaitSignal(t, ended, "Upgrade peer exit")
			c, err := (&net.Dialer{}).DialContext(loopContext(t), "tcp", p.Addr())
			if err == nil {
				_ = c.Close()
				t.Fatal("proxy listener is still open")
			}
		})
	}
}

func checkBrowserProxyCancel(t *testing.T) {
	for _, phase := range []string{"resolve", "dial"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(loopContext(t))
			defer cancel()
			entered, stopped := make(chan struct{}), make(chan struct{})
			block := func(ctx context.Context) error {
				close(entered)
				<-ctx.Done()
				close(stopped)
				return ctx.Err()
			}
			access := WebAccess{
				Resolve: func(ctx context.Context, _ string) ([]netip.Addr, error) {
					if phase == "resolve" {
						return nil, block(ctx)
					}
					return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
				},
				Dial: func(ctx context.Context, _, _ string) (net.Conn, error) { return nil, block(ctx) },
			}
			p := proxyTestStart(t, ctx, access)
			c, err := net.Dial("tcp", p.Addr())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			_, _ = io.WriteString(c, "GET http://public.test/ HTTP/1.1\r\nHost: public.test\r\n\r\n")
			awaitSignal(t, entered, phase+" admission")
			cancel()
			awaitSignal(t, stopped, phase+" cancellation")
			closed := make(chan error, 1)
			go func() { closed <- p.Close() }()
			if err := awaitSignal(t, closed, "canceled proxy join"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
