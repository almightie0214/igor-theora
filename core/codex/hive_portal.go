package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// HivePortalBase is the portal API host whose session cookie carries the balance.
const HivePortalBase = "https://portal-customer-api.thehive.ai"

const (
	portalTimeout = 15 * time.Second
	portalLimit   = 64 << 10
)

var ErrPortalLogin = errors.New("hive portal login required")

// PortalCookie is one portal API host cookie; a zero Expires is a session cookie.
type PortalCookie struct {
	Name    string    `json:"name"`
	Value   string    `json:"value"`
	Path    string    `json:"path"`
	Expires time.Time `json:"expires"`
}

// HivePortal holds the cookies for the portal API host and the organization
// whose balance is read. Both methods update Cookies in place.
type HivePortal struct {
	Org     string         `json:"org_id"`
	Cookies []PortalCookie `json:"cookies"`
}

// FindOrg puts the default organization id, or the only organization id, in Org.
func (p *HivePortal) FindOrg(ctx context.Context, client *http.Client, base string, now time.Time) error {
	data, err := p.get(ctx, client, base, "/api/organization", now)
	if err != nil {
		return err
	}
	type org struct {
		ID      *json.Number `json:"id"`
		Default bool         `json:"default"`
	}
	var body struct {
		Data struct {
			Results []org `json:"results"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &body) != nil || body.Data.Results == nil {
		return ErrQuotaFormat
	}
	var chosen *json.Number
	for _, candidate := range body.Data.Results {
		if candidate.Default {
			chosen = candidate.ID
			break
		}
	}
	if chosen == nil && len(body.Data.Results) == 1 {
		chosen = body.Data.Results[0].ID
	}
	if chosen == nil {
		return errors.New("Hive 조직을 고를 수 없음")
	}
	id, err := strconv.ParseInt(chosen.String(), 10, 64)
	if err != nil {
		return ErrQuotaFormat
	}
	p.Org = strconv.FormatInt(id, 10)
	return nil
}

// Balance reads the organization balance as the same Credits label Coral shows.
func (p *HivePortal) Balance(ctx context.Context, client *http.Client, base string, now time.Time) (Quota, error) {
	data, err := p.get(ctx, client, base, "/api/organization/"+url.PathEscape(p.Org)+"/balance", now)
	if err != nil {
		return Quota{}, err
	}
	var body struct {
		Data struct {
			Billing *struct {
				Balance *string `json:"balance"`
			} `json:"billing_info"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &body) != nil || body.Data.Billing == nil || body.Data.Billing.Balance == nil {
		return Quota{}, ErrQuotaFormat
	}
	balance, err := strconv.ParseFloat(*body.Data.Billing.Balance, 64)
	if err != nil {
		return Quota{}, ErrQuotaFormat
	}
	q := Quota{Credits: "$" + strconv.FormatFloat(balance, 'f', 2, 64), CreditState: "none"}
	if balance > 0 {
		q.CreditState = "usable"
	}
	return q, nil
}

func (p *HivePortal) get(ctx context.Context, client *http.Client, base, path string, now time.Time) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, portalTimeout)
	defer cancel()
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return nil, errors.New("invalid hive portal endpoint")
	}
	req.Header.Set("Accept", "application/json")
	if cookie := p.cookieHeader(path, now); cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("hive portal request: %w", ErrProviderUnavailable)
	}
	defer resp.Body.Close()
	p.adoptCookies(resp.Cookies(), now)
	data, err := io.ReadAll(io.LimitReader(resp.Body, portalLimit))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("read hive portal response: %w", ErrProviderUnavailable)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, ErrPortalLogin
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &ErrProviderRejected{Status: resp.StatusCode, Body: safeBody(data, p.cookieValues()...)}
	}
	return data, nil
}

// cookieHeader sends the live cookies whose path is a prefix of the request path.
func (p *HivePortal) cookieHeader(path string, now time.Time) string {
	var parts []string
	for _, c := range p.Cookies {
		if c.Name == "" || (!c.Expires.IsZero() && !c.Expires.After(now)) || !strings.HasPrefix(path, portalPath(c.Path)) {
			continue
		}
		parts = append(parts, c.Name+"="+c.Value)
	}
	return strings.Join(parts, "; ")
}

func portalPath(path string) string {
	if path == "" {
		return "/"
	}
	return path
}

func (p *HivePortal) cookieValues() []string {
	values := make([]string, 0, len(p.Cookies))
	for _, c := range p.Cookies {
		if c.Value != "" {
			values = append(values, c.Value)
		}
	}
	return values
}

// adoptCookies replaces cookies by name, ignores the Domain attribute, and
// extends or drops them from Max-Age and Expires exactly as the portal states.
func (p *HivePortal) adoptCookies(received []*http.Cookie, now time.Time) {
	for _, c := range received {
		if c.Name == "" {
			continue
		}
		if c.MaxAge < 0 {
			p.removeCookie(c.Name)
			continue
		}
		next := PortalCookie{Name: c.Name, Value: c.Value, Path: portalPath(c.Path)}
		switch {
		case c.MaxAge > 0:
			next.Expires = now.Add(time.Duration(c.MaxAge) * time.Second)
		case !c.Expires.IsZero():
			if !c.Expires.After(now) {
				p.removeCookie(c.Name)
				continue
			}
			next.Expires = c.Expires
		}
		p.setCookie(next)
	}
}

func (p *HivePortal) setCookie(next PortalCookie) {
	for i := range p.Cookies {
		if p.Cookies[i].Name == next.Name {
			p.Cookies[i] = next
			return
		}
	}
	p.Cookies = append(p.Cookies, next)
}

func (p *HivePortal) removeCookie(name string) {
	for i := range p.Cookies {
		if p.Cookies[i].Name == name {
			p.Cookies = append(p.Cookies[:i], p.Cookies[i+1:]...)
			return
		}
	}
}
