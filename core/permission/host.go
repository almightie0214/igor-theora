package permission

import (
	"net"
	"strings"

	"golang.org/x/net/idna"

	"github.com/almightie0214/igor-theora/core/lang"
)

func NormalizeHost(name string) (string, error) {
	if ip := net.ParseIP(strings.TrimSuffix(name, ".")); ip != nil {
		return ip.String(), nil
	}
	host, err := idna.Lookup.ToASCII(name)
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if err != nil || host == "" || strings.Contains(host, "..") || strings.HasPrefix(host, ".") {
		return "", lang.Errorf("잘못된 호스트 이름")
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

// Network applies domain rules before an interactive or model decision.
func (r *Rules) Network(project, host string) (bool, string, bool) {
	q, ok := r.request(At(project), "web", host)
	if !ok || host == "web_search" {
		return false, "잘못된 호스트 이름", true
	}
	var allow *Rule
	for _, rule := range r.entries {
		if rule.Action != "web" || rule.Target == "web_search" || !r.matches(rule, q) {
			continue
		}
		if rule.Effect == "deny" {
			return false, "거부 규칙 web " + rule.Target, true
		}
		if rule.Effect == "allow" {
			allow = &rule
		}
	}
	if allow != nil {
		return true, "허용 규칙 web " + allow.Target, true
	}
	return false, "", false
}
