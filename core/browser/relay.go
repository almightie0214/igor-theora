package browser

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Why a page did not get to an address.
var (
	ErrConsole = lang.Errorf("이 콘솔의 주소라 막았습니다")
	ErrPrivate = lang.Errorf("공개된 주소가 아니라 막았습니다")
	ErrRule    = lang.Errorf("웹 권한 규칙으로 막은 주소입니다")
	ErrNobody  = lang.Errorf("이 주소에서 도는 서버가 없습니다")
	ErrNoName  = lang.Errorf("없는 주소입니다")
)

// PlaceError names the places that the pages of a conversation were let reach by nobody, each as Place does.
type PlaceError string

func (e PlaceError) Error() string { return e.Unwrap().Error() }
func (e PlaceError) Unwrap() error {
	return lang.Errorf("허락하지 않은 곳이라 막았습니다: %s", string(e))
}
func (e PlaceError) Places() []string { return strings.Split(string(e), ", ") }

// after adds the places to those that an error named before. A page can think up any number of them.
func (e PlaceError) after(before error) PlaceError {
	was, ok := before.(PlaceError)
	if !ok {
		return e
	}
	if places := was.Places(); len(places) >= 10 || slices.Contains(places, string(e)) {
		return was
	}
	return was + ", " + e
}

// Place names where an address leads: a port of this computer, as localhost:5173, or a host elsewhere.
func Place(host string, port int) string {
	if Local(host) {
		return "localhost:" + strconv.Itoa(port)
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

// itself are the hosts that browsers go to on their own account, over the way that they have for a page.
var itself = []string{"edge.microsoft.com", "www.bing.com", "content-autofill.googleapis.com", "www.google.com"}

// Itself tells whether it may be the browser that asks for a host and no page.
func Itself(host string) bool { return slices.Contains(itself, host) }

// relay is the only way that requests of the browser go. It listens on this computer, where any program could use it to get
// past the web rules, so it serves only who names a part and knows its password. The browser itself has none: what it asks for
// on its own account goes nowhere.
type relay struct {
	listener net.Listener
	server   http.Server
	own      func(port int) bool // the console's

	mu    sync.Mutex
	parts map[string]*part // by password
}

// part is what the pages of one kind in one conversation reach. They share no cookies with any other.
type part struct {
	// local pages are of this computer. They reach what they were let there and elsewhere, all others any public address.
	local    bool
	password string
	denied   func(host string) bool
	let      func(ctx context.Context, host string, port int) bool
	kept     func(PlaceError)
	relay    *relay
	forward  httputil.ReverseProxy

	mu     sync.Mutex
	failed map[string]error // by host and port, why the last try went wrong
	lines  map[*line]bool   // that are open
}

// line is a connection to somewhere.
type line struct {
	net.Conn
	of *part
}

func (l *line) Close() error {
	l.of.mu.Lock()
	delete(l.of.lines, l)
	l.of.mu.Unlock()
	return l.Conn.Close()
}

// cut ends all connections, so that each that is made again is judged again.
func (p *part) cut() {
	p.mu.Lock()
	lines := slices.Collect(maps.Keys(p.lines))
	p.mu.Unlock()
	for _, l := range lines {
		l.Close()
	}
}

func openRelay(own func(int) bool) (*relay, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	r := &relay{listener: listener, own: own, parts: map[string]*part{}}
	r.server = http.Server{Handler: r, ReadHeaderTimeout: stall, ErrorLog: log.New(io.Discard, "", 0)}
	go r.server.Serve(listener)
	return r, nil
}

func (r *relay) port() int { return r.listener.Addr().(*net.TCPAddr).Port }

func (r *relay) add(p *part) *part {
	p.password, p.relay, p.failed, p.lines = rand.Text(), r, map[string]error{}, map[*line]bool{}
	p.forward = httputil.ReverseProxy{
		Rewrite: func(*httputil.ProxyRequest) {},
		// Each part has its own connections, or one would go on over what another was let open.
		Transport:    &http.Transport{DialContext: p.dial, IdleConnTimeout: time.Minute, DisableCompression: true},
		ErrorLog:     r.server.ErrorLog,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) { drop(w) },
	}
	r.mu.Lock()
	r.parts[p.password] = p
	r.mu.Unlock()
	return p
}

func (r *relay) remove(p *part) {
	r.mu.Lock()
	delete(r.parts, p.password)
	r.mu.Unlock()
	p.cut()
}

func (r *relay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	// Only a request's own Authorization can be read by its method.
	_, password, _ := (&http.Request{Header: http.Header{"Authorization": req.Header["Proxy-Authorization"]}}).BasicAuth()
	r.mu.Lock()
	p := r.parts[password]
	r.mu.Unlock()
	switch {
	case p == nil:
		w.Header().Set("Proxy-Authenticate", `Basic realm="Theora"`)
		w.WriteHeader(http.StatusProxyAuthRequired)
	case req.Method == http.MethodConnect:
		p.tunnel(w, req)
	case req.URL.Scheme == "http" && req.URL.Host != "":
		p.forward.ServeHTTP(w, req)
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

// drop ends a request without an answer, which the browser shows as a failure and not as a page.
func drop(w http.ResponseWriter) {
	if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
		c.Close()
	}
}

func (p *part) tunnel(w http.ResponseWriter, req *http.Request) {
	there, err := p.dial(req.Context(), "tcp", req.URL.Host)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	defer there.Close()
	here, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer here.Close()
	if _, err := io.WriteString(here, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	go func() {
		_, _ = io.Copy(there, buffered)
		there.Close()
		here.Close()
	}()
	_, _ = io.Copy(here, there)
}

// dial looks the name up itself and goes to the address that it judged, so that a name cannot lead elsewhere afterwards.
func (p *part) dial(ctx context.Context, _, address string) (net.Conn, error) {
	c, err := p.connect(ctx, address)
	if place, ok := err.(PlaceError); ok && !Itself(string(place)) {
		p.kept(place)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.failed) > 200 { // A page can think up any number of them.
		clear(p.failed)
	}
	delete(p.failed, address)
	if err != nil {
		p.failed[address] = err
		return nil, err
	}
	l := &line{c, p}
	p.lines[l] = true
	return l, nil
}

// why gives the reason that the last try to reach an address went wrong, nil if it did not.
func (p *part) why(address string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failed[address]
}

func (p *part) connect(ctx context.Context, address string) (net.Conn, error) {
	host, number, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(number)
	if err != nil {
		return nil, err
	}
	if p.denied(host) {
		return nil, ErrRule
	}
	if p.local && elsewhere(host) && !p.let(ctx, host, port) {
		return nil, PlaceError(Place(host, port))
	}
	found, err := lookUp(ctx, host)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrNoName
	}
	dialer := net.Dialer{Timeout: stall}
	for _, ip := range found {
		refused := p.judge(ctx, ip, port)
		if refused != nil {
			err = cmp.Or(err, refused)
			continue
		}
		c, failed := dialer.DialContext(ctx, "tcp", netip.AddrPortFrom(ip, uint16(port)).String())
		if failed == nil {
			return c, nil
		}
		err = failed
		if errors.Is(failed, syscall.ECONNREFUSED) || errors.Is(failed, connectionRefused) {
			err = ErrNobody
		}
	}
	return nil, err
}

func (p *part) judge(ctx context.Context, ip netip.Addr, port int) error {
	if !ip.IsLoopback() {
		if public(ip) {
			return nil
		}
		return ErrPrivate
	}
	switch {
	case p.relay.own(port), port == p.relay.port():
		return ErrConsole
	case !p.local:
		return ErrPrivate
	case !p.let(ctx, "localhost", port):
		return PlaceError(Place("localhost", port))
	}
	return nil
}

// elsewhere tells whether a host may be one of another computer, before it is looked up: a name can carry something out by that
// alone.
func elsewhere(host string) bool {
	ip, err := netip.ParseAddr(host)
	return !Local(host) && (err != nil || public(ip.Unmap()))
}

// Local tells whether a host is this computer by its name alone, as browsers do.
func Local(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().IsLoopback()
	}
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

func lookUp(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip.Unmap()}, nil
	}
	if Local(host) {
		return []netip.Addr{netip.AddrFrom4([4]byte{127, 0, 0, 1}), netip.IPv6Loopback()}, nil
	}
	found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	for i, ip := range found {
		found[i] = ip.Unmap()
	}
	return found, err
}

var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"),
	// These lead to an IPv4 address that is written in them, or to a site of old.
	netip.MustParsePrefix("::/96"), netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("fec0::/10"),
}

// public tells whether an address is out on the internet: not this computer, nor another device that it shares a network with.
func public(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || slices.ContainsFunc(special, func(p netip.Prefix) bool { return p.Contains(ip) }) {
		return false
	}
	here, err := net.InterfaceAddrs()
	return err == nil && !slices.ContainsFunc(here, func(a net.Addr) bool {
		n, ok := a.(*net.IPNet)
		return ok && n.Contains(ip.AsSlice())
	})
}
