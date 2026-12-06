package permission

import (
	"errors"
	"net"
	"strings"

	"golang.org/x/net/idna"
)

func NormalizeHost(name string) (string, error) {
	if ip := net.ParseIP(strings.TrimSuffix(name, ".")); ip != nil {
		return ip.String(), nil
	}
	host, err := idna.Lookup.ToASCII(name)
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if err != nil || host == "" || strings.Contains(host, "..") || strings.HasPrefix(host, ".") {
		return "", errors.New("잘못된 호스트 이름")
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String(), nil
	}
	return host, nil
}

func (r *Rule) normalizeHost() error {
	if r.Action != "web" || r.Target == "*" || r.Target == "web_search" {
		return nil
	}
	host, err := NormalizeHost(r.Target)
	if err == nil {
		r.Target = host
	}
	return err
}

func webMatches(pattern, host string) bool {
	if pattern == "*" {
		return host != "web_search"
	}
	if pattern == "web_search" || host == "web_search" {
		return pattern == host
	}
	return HostWithin(host, pattern)
}

// HostWithin compares normalized hosts.
func HostWithin(host, parent string) bool {
	return host == parent || strings.HasSuffix(host, "."+parent) && net.ParseIP(parent) == nil && net.ParseIP(host) == nil
}
