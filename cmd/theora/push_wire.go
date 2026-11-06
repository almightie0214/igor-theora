package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

type pushPayload struct {
	Body  []byte
	Topic string
}

type pushResult int

const (
	pushFailed pushResult = iota
	pushAccepted
	pushExpired
)

func pushEndpoint(endpoint string) (*url.URL, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Fragment != "" || strings.Contains(endpoint, "#") || u.Hostname() == "" || (u.Port() != "" && u.Port() != "443") {
		return nil, errors.New("invalid push destination")
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) != nil {
		return nil, errors.New("invalid push destination")
	}
	for _, domain := range []string{"fcm.googleapis.com", "updates.push.services.mozilla.com", "push.apple.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return u, nil
		}
	}
	return nil, errors.New("invalid push destination")
}

func pushDial(ctx context.Context, network, address string) (net.Conn, error) {
	return pushDialWith(ctx, network, address, net.DefaultResolver.LookupNetIP, (&net.Dialer{}).DialContext)
}

func pushDialWith(ctx context.Context, network, address string, lookup func(context.Context, string, string) ([]netip.Addr, error), dial func(context.Context, string, string) (net.Conn, error)) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "443" {
		return nil, errors.New("invalid push connection")
	}
	if _, err := pushEndpoint("https://" + host); err != nil {
		return nil, errors.New("invalid push connection")
	}
	ips, err := lookup(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("push lookup failed")
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
			return nil, errors.New("invalid push address")
		}
	}
	return dial(ctx, network, net.JoinHostPort(ips[0].String(), port))
}

func pushOriginValid(origin string) bool {
	sub, err := url.Parse(origin)
	return err == nil && sub.Scheme == "https" && sub.Host != "" && sub.Host == strings.ToLower(sub.Host) && strings.HasSuffix(sub.Host, ".ts.net") && sub.User == nil && sub.Opaque == "" && sub.Path == "" && sub.RawQuery == "" && !sub.ForceQuery && sub.Fragment == "" && !strings.Contains(origin, "#")
}

// Transport may start a dial after request cancellation; close prevents late work and joins active dials.
type pushConnections struct {
	ctx    context.Context
	dial   func(context.Context, string, string) (net.Conn, error)
	mu     sync.Mutex
	closed bool
	active sync.WaitGroup
	opened []net.Conn
}

func (p *pushConnections) connect(_ context.Context, network, address string) (net.Conn, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errors.New("push connection closed")
	}
	p.active.Add(1)
	p.mu.Unlock()
	defer p.active.Done()
	// Transport's dial context can outlive the request, so use the owning context.
	conn, err := p.dial(p.ctx, network, address)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.opened = append(p.opened, conn)
	p.mu.Unlock()
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		conn.Close()
		return nil, err
	}
	secure := tls.Client(conn, &tls.Config{ServerName: host})
	if err := secure.HandshakeContext(p.ctx); err != nil {
		conn.Close()
		return nil, err
	}
	return secure, nil
}

func (p *pushConnections) close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.active.Wait()
	for _, conn := range p.opened {
		conn.Close()
	}
}

func sendPush(ctx context.Context, transport http.RoundTripper, key *ecdsa.PrivateKey, endpoint, origin string, now time.Time, payload *pushPayload) (pushResult, error) {
	return sendPushWithDial(ctx, transport, key, endpoint, origin, now, payload, pushDial)
}

func sendPushWithDial(ctx context.Context, transport http.RoundTripper, key *ecdsa.PrivateKey, endpoint, origin string, now time.Time, payload *pushPayload, dial func(context.Context, string, string) (net.Conn, error)) (pushResult, error) {
	u, err := pushEndpoint(endpoint)
	if err != nil {
		return pushFailed, err
	}
	if !pushOriginValid(origin) {
		return pushFailed, errors.New("invalid push origin")
	}
	if payload != nil && (len(payload.Topic) > 32 || strings.Trim(payload.Topic, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") != "") {
		return pushFailed, errors.New("invalid push topic")
	}
	token, err := pushToken(key, "https://"+strings.ToLower(u.Hostname()), origin, now)
	if err != nil {
		return pushFailed, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	if transport == nil {
		connections := &pushConnections{ctx: ctx, dial: dial}
		wire := &http.Transport{DialTLSContext: connections.connect, DisableKeepAlives: true}
		transport = wire
		defer func() {
			cancel()
			connections.close()
			wire.CloseIdleConnections()
		}()
	} else {
		defer cancel()
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := pushRequest(ctx, endpoint, "vapid t="+token+", k="+pushPublicKey(key), payload)
	if err != nil {
		return pushFailed, err
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return pushFailed, ctx.Err()
		}
		return pushFailed, errors.New("push transport failed")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return pushAccepted, nil
	case resp.StatusCode == 404 || resp.StatusCode == 410:
		return pushExpired, nil
	default:
		return pushFailed, errors.New("push service rejected request")
	}
}

func pushRequest(ctx context.Context, endpoint, authorization string, payload *pushPayload) (*http.Request, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload.Body)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return nil, errors.New("invalid push request")
	}
	req.Header.Set("Authorization", authorization)
	req.Header.Set("TTL", "86400")
	if payload != nil {
		req.Header.Set("Content-Encoding", "aes128gcm")
		req.Header.Set("Content-Type", "application/octet-stream")
		if payload.Topic != "" {
			req.Header.Set("Topic", payload.Topic)
		}
	}
	return req, nil
}
