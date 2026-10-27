package main

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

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

func sendPush(ctx context.Context, transport http.RoundTripper, key *ecdsa.PrivateKey, endpoint, origin string, now time.Time) (pushResult, error) {
	u, err := pushEndpoint(endpoint)
	if err != nil {
		return pushFailed, err
	}
	if !pushOriginValid(origin) {
		return pushFailed, errors.New("invalid push origin")
	}
	token, err := pushToken(key, "https://"+strings.ToLower(u.Hostname()), origin, now)
	if err != nil {
		return pushFailed, err
	}
	if transport == nil {
		transport = &http.Transport{DialContext: pushDial, DisableKeepAlives: true}
	}
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return pushFailed, errors.New("invalid push request")
	}
	req.Header.Set("Authorization", "vapid t="+token+", k="+pushPublicKey(key))
	req.Header.Set("TTL", "86400")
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
