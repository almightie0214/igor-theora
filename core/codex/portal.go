package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

const HivePortalBase = "https://portal-customer-api.thehive.ai"
const ClaudeConsoleBase = "https://platform.claude.com"

const (
	portalTimeout = 15 * time.Second
	portalLimit   = 64 << 10
)

var ErrPortalLogin = errors.New("portal login required")

// A zero Expires is a session cookie.
type PortalCookie struct {
	Name    string    `json:"name"`
	Value   string    `json:"value"`
	Path    string    `json:"path"`
	Expires time.Time `json:"expires"`
}

// Cookie-authenticated requests update Cookies so callers can persist rotated sessions.
type Portal struct {
	Org        string         `json:"org_id"`
	Cookies    []PortalCookie `json:"cookies"`
	SessionKey string         `json:"session_key,omitempty"`
}

func (p *Portal) HiveOrg(ctx context.Context, client *http.Client, base string, now time.Time) error {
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
		return errors.New(lang.Text(lang.Current(), "Hive 조직을 고를 수 없음"))
	}
	id, err := strconv.ParseInt(chosen.String(), 10, 64)
	if err != nil {
		return ErrQuotaFormat
	}
	p.Org = strconv.FormatInt(id, 10)
	return nil
}

// Credits uses the same label Coral shows.
func (p *Portal) HiveBalance(ctx context.Context, client *http.Client, base string, now time.Time) (Quota, error) {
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
	if err != nil || math.IsNaN(balance) || math.IsInf(balance, 0) {
		return Quota{}, ErrQuotaFormat
	}
	q := Quota{Credits: "$" + strconv.FormatFloat(balance, 'f', 2, 64), CreditState: "none"}
	if balance > 0 {
		q.CreditState = "usable"
	}
	return q, nil
}

func (p *Portal) ClaudeBalance(ctx context.Context, client *http.Client, base string, now time.Time) (Quota, error) {
	data, err := p.get(ctx, client, base, "/api/organizations/"+url.PathEscape(p.Org)+"/prepaid/credits", now)
	if err != nil {
		var rejected *ErrProviderRejected
		if errors.As(err, &rejected) && rejected.Status == http.StatusNotFound {
			return Quota{}, ErrPortalLogin
		}
		return Quota{}, err
	}
	var body struct {
		Amount   *int64 `json:"amount"`
		Currency string `json:"currency"`
	}
	if json.Unmarshal(data, &body) != nil || body.Amount == nil || *body.Amount < 0 || body.Currency != "USD" {
		return Quota{}, ErrQuotaFormat
	}
	amount := *body.Amount
	q := Quota{Credits: fmt.Sprintf("$%d.%02d", amount/100, amount%100), CreditState: "none"}
	if amount > 0 {
		q.CreditState = "usable"
	}
	return q, nil
}

func (p *Portal) get(ctx context.Context, client *http.Client, base, path string, now time.Time) ([]byte, error) {
	return p.request(ctx, client, base, path, now, false)
}

func (p *Portal) request(ctx context.Context, client *http.Client, base, path string, now time.Time, session bool) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, portalTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return nil, errors.New("invalid portal endpoint")
	}
	req.Header.Set("Accept", "application/json")
	var sent []string
	if session {
		if !validPortalHeader(p.SessionKey) || !validPortalHeader(p.Org) {
			return nil, ErrPortalLogin
		}
		sent = []string{p.SessionKey}
		req.Header.Set("Authorization", "Bearer "+p.SessionKey)
		req.Header.Set("OpenAI-Organization", p.Org)
	} else {
		sent = p.cookieValues()
		if cookie := p.cookieHeader(path, now); cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
	}
	resp, err := portalClient(client).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("portal request: %w", ErrProviderUnavailable)
	}
	defer resp.Body.Close()
	received := resp.Cookies()
	if !session {
		p.adoptCookies(received, now)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, portalLimit))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("read portal response: %w", ErrProviderUnavailable)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, ErrPortalLogin
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &ErrProviderRejected{Status: resp.StatusCode, Body: safeBody(data, portalSecrets(sent, received, p.cookieValues())...)}
	}
	return data, nil
}

// Forbids redirects without changing the caller's client, so a 3xx stays this lookup's response.
func portalClient(client *http.Client) *http.Client {
	if client == nil {
		client = http.DefaultClient
	}
	return &http.Client{
		Transport:     client.Transport,
		Timeout:       client.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Keeps every cookie the request and response carried, so a replaced or dropped cookie stays hidden in an error body.
func portalSecrets(sent []string, received []*http.Cookie, current []string) []string {
	values := append([]string{}, sent...)
	for _, c := range received {
		values = append(values, c.Value)
	}
	for _, value := range current {
		values = append(values, value)
	}
	return values
}

func (p *Portal) cookieHeader(path string, now time.Time) string {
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

func (p *Portal) cookieValues() []string {
	values := make([]string, 0, len(p.Cookies))
	for _, c := range p.Cookies {
		if c.Value != "" {
			values = append(values, c.Value)
		}
	}
	return values
}

// Ignores the Domain attribute.
func (p *Portal) adoptCookies(received []*http.Cookie, now time.Time) {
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

func (p *Portal) setCookie(next PortalCookie) {
	for i := range p.Cookies {
		if p.Cookies[i].Name == next.Name {
			p.Cookies[i] = next
			return
		}
	}
	p.Cookies = append(p.Cookies, next)
}

func (p *Portal) removeCookie(name string) {
	for i := range p.Cookies {
		if p.Cookies[i].Name == name {
			p.Cookies = append(p.Cookies[:i], p.Cookies[i+1:]...)
			return
		}
	}
}
