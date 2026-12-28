package permission

import (
	"net"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"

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

// Site is the part of a host whose owner has all of it, such as example.com of www.example.com.
func Site(host string) string {
	host, err := NormalizeHost(host)
	if err != nil || net.ParseIP(host) != nil {
		return host
	}
	if domain, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return domain
	}
	return host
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
func (r *Rules) Network(project, host string) (bool, *lang.Text, bool) {
	q, ok := r.request(At(project), "web", host)
	if !ok || host == "web_search" {
		return false, lang.Textf("잘못된 호스트 이름"), true
	}
	var allow *Rule
	for _, rule := range r.entries {
		if rule.Action != "web" || rule.Target == "web_search" || !r.matches(rule, q) {
			continue
		}
		if rule.Effect == "deny" {
			return false, lang.Textf("거부 규칙 web %s", rule.Target), true
		}
		if rule.Effect == "allow" {
			allow = &rule
		}
	}
	if allow != nil {
		return true, lang.Textf("허용 규칙 web %s", allow.Target), true
	}
	return false, nil, false
}
