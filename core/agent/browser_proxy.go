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
	"strconv"
	"strings"
	"sync"
)

// browserProxy belongs to one run. It never uses environment proxies.
type browserProxy struct {
	ctx      context.Context
	cancel   context.CancelFunc
	listener net.Listener
	access   WebAccess
	mu       sync.Mutex
	closed   bool
	ports    map[int]bool
	conns    map[net.Conn]bool
	once     sync.Once
	workers  sync.WaitGroup
	closeErr error
}

func startBrowserProxy(ctx context.Context, access WebAccess) (*browserProxy, error) {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	p := &browserProxy{ctx: ctx, cancel: cancel, listener: listener, access: access,
		ports: make(map[int]bool), conns: make(map[net.Conn]bool)}
	p.workers.Add(2)
	go p.accept()
	go func() {
		defer p.workers.Done()
		<-ctx.Done()
		p.shutdown()
	}()
	return p, nil
}

func (p *browserProxy) Addr() string { return p.listener.Addr().String() }

func (p *browserProxy) AllowPort(port int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed && port > 0 && port <= 65535 {
		p.ports[port] = true
	}
}

func (p *browserProxy) RemovePort(port int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.ports, port)
}

func (p *browserProxy) Close() error {
	p.shutdown()
	p.workers.Wait()
	return p.closeErr
}

func (p *browserProxy) shutdown() {
	p.once.Do(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.closed = true
		p.cancel()
		p.closeErr = p.listener.Close()
		for c := range p.conns {
			_ = c.Close()
		}
	})
}

func (p *browserProxy) track(c net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		_ = c.Close()
		return false
	}
	p.conns[c] = true
	return true
}

func (p *browserProxy) release(c net.Conn) {
	_ = c.Close()
	p.mu.Lock()
	delete(p.conns, c)
	p.mu.Unlock()
}

func (p *browserProxy) accept() {
	defer p.workers.Done()
	for {
		c, err := p.listener.Accept()
		if err != nil {
			return
		}
		if !p.track(c) {
			return
		}
		p.workers.Add(1)
		go func() {
			defer p.workers.Done()
			defer p.release(c)
			p.serve(c)
		}()
	}
}

func browserProxyAddress(req *http.Request) (string, error) {
	address := req.URL.Host
	if req.Method != http.MethodConnect {
		if (req.URL.Scheme != "http" && req.URL.Scheme != "ws") || address == "" || req.URL.User != nil {
			return "", errors.New("require absolute HTTP request")
		}
		if req.URL.Port() == "" {
			address = net.JoinHostPort(req.URL.Hostname(), "80")
		}
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return "", errors.New("invalid proxy destination")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", errors.New("invalid proxy port")
	}
	return net.JoinHostPort(host, strconv.Itoa(n)), nil
}

func (p *browserProxy) dial(address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	resolve := p.access.Resolve
	if resolve == nil {
		resolve = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		ips, err = resolve(p.ctx, host)
		if err != nil {
			return nil, err
		}
	}
	allLoopback := len(ips) > 0
	for _, ip := range ips {
		allLoopback = allLoopback && ip.Unmap().IsLoopback()
	}
	n, _ := strconv.Atoi(port)
	p.mu.Lock()
	allowed := p.ports[n]
	p.mu.Unlock()
	if allLoopback && allowed {
		dial := p.access.Dial
		if dial == nil {
			dial = (&net.Dialer{}).DialContext
		}
		return dial(p.ctx, "tcp", net.JoinHostPort(ips[0].String(), port))
	}
	// Reuse read_url's public-IP policy without resolving the name a second time.
	access := p.access
	access.Resolve = func(context.Context, string) ([]netip.Addr, error) { return ips, nil }
	return webDial(access)(p.ctx, "tcp", address)
}

func (p *browserProxy) serve(client net.Conn) {
	reader := bufio.NewReader(client)
	req, err := http.ReadRequest(reader)
	if err != nil {
		browserProxyError(client, http.StatusBadRequest)
		return
	}
	// Closing an unread request body can block; the owning connection is closed
	// by release instead, including when policy rejects a streaming request.
	address, err := browserProxyAddress(req)
	if err != nil {
		browserProxyError(client, http.StatusBadRequest)
		return
	}
	upstream, err := p.dial(address)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, errWebDenied) {
			status = http.StatusForbidden
		}
		browserProxyError(client, status)
		return
	}
	if !p.track(upstream) {
		return
	}
	defer p.release(upstream)
	if req.Method == http.MethodConnect {
		if _, err := io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n"); err == nil {
			browserProxyTunnel(client, reader, upstream, upstream)
		}
		return
	}
	browserProxyForward(client, reader, upstream, req)
}

func browserProxyError(c net.Conn, status int) {
	_, _ = fmt.Fprintf(c, "HTTP/1.1 %d %s\r\nConnection: close\r\nContent-Length: 0\r\n\r\n", status, http.StatusText(status))
}

func browserProxyHeaders(header http.Header) bool {
	upgrade := header.Get("Upgrade")
	isUpgrade := false
	for _, value := range header.Values("Connection") {
		for _, token := range strings.Split(value, ",") {
			token = strings.TrimSpace(token)
			if strings.EqualFold(token, "upgrade") && upgrade != "" {
				isUpgrade = true
			}
			header.Del(token)
		}
	}
	for name := range header {
		if strings.HasPrefix(strings.ToLower(name), "proxy-") {
			header.Del(name)
		}
	}
	for _, name := range []string{"Connection", "Keep-Alive", "Te", "Trailer", "Transfer-Encoding", "Upgrade"} {
		header.Del(name)
	}
	if isUpgrade {
		header.Set("Connection", "Upgrade")
		header.Set("Upgrade", upgrade)
	}
	return isUpgrade
}

func browserProxyForward(client net.Conn, reader *bufio.Reader, upstream net.Conn, req *http.Request) {
	req.Close = !browserProxyHeaders(req.Header)
	req.Host = req.URL.Host
	req.RequestURI = ""
	req.URL.Scheme, req.URL.Host = "", ""
	written := make(chan struct{})
	go func() {
		// A rejected upload can fail to write while its real response is still
		// readable. Only the response reader decides whether to return 502.
		_ = req.Write(upstream)
		close(written)
	}()
	defer func() {
		// Abort any remaining upload after forwarding the final response, then
		// join the writer even when it was blocked reading the browser body.
		_ = client.Close()
		_ = upstream.Close()
		<-written
	}()
	upReader := bufio.NewReader(upstream)
	for {
		resp, err := http.ReadResponse(upReader, req)
		if err != nil {
			browserProxyError(client, http.StatusBadGateway)
			return
		}
		if resp.StatusCode == http.StatusSwitchingProtocols {
			_, err = fmt.Fprintf(client, "HTTP/1.1 %s\r\n", resp.Status)
			if err == nil {
				err = resp.Header.Write(client)
			}
			if err == nil {
				_, err = io.WriteString(client, "\r\n")
			}
			if err == nil {
				// The tunnel takes over the same readers and writers only after
				// the HTTP request writer has finished using them.
				<-written
				browserProxyTunnel(client, reader, upstream, upReader)
			}
			return
		}
		if resp.StatusCode < 200 {
			if err := resp.Write(client); err != nil {
				return
			}
			continue
		}
		resp.Close = true
		_ = resp.Write(client)
		_ = resp.Body.Close()
		return
	}
}

func browserProxyTunnel(client net.Conn, clientReader io.Reader, upstream net.Conn, upstreamReader io.Reader) {
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(upstream, clientReader)
		_ = client.Close()
		_ = upstream.Close()
		close(done)
	}()
	_, _ = io.Copy(client, upstreamReader)
	_ = client.Close()
	_ = upstream.Close()
	<-done
}
