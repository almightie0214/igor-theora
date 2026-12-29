package codex

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

var (
	ErrNotLoggedIn      = lang.Errorf("not logged in; run theora login <provider>")
	ErrAuthFileInvalid  = lang.Errorf("authentication file is invalid")
	ErrAccountIDMissing = errors.New("account_id_missing")
)

// Once shared with a Client, exported fields must not be modified directly.
type Auth struct {
	Provider       string          `json:"provider"`
	APIKey         string          `json:"api_key,omitempty"`
	AccessToken    string          `json:"access_token,omitempty"`
	RefreshToken   string          `json:"refresh_token,omitempty"`
	IDToken        string          `json:"id_token,omitempty"`
	AccountID      string          `json:"account_id,omitempty"`
	Email          string          `json:"email,omitempty"`
	ExpiresAt      time.Time       `json:"expires_at,omitzero"`
	ServiceAccount json.RawMessage `json:"service_account,omitempty"`
	// The profile may be shared by homes with different endpoints for the same ID.
	BaseURL    string `json:"base_url,omitempty"`
	Format     string `json:"format,omitempty"`
	keyHeader  string
	tokenMu    sync.Mutex
	token      string
	tokenUntil time.Time
	path       string
	mu         sync.Mutex
	exchanges  uint64
}

func LoadAuth(path string, p Provider) (*Auth, error) {
	data, err := fileio.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotLoggedIn
	}
	if err != nil {
		return nil, lang.Errorf("read authentication file: %w", err)
	}
	auth := &Auth{path: path, keyHeader: p.KeyHeader}
	if json.Unmarshal(data, auth) != nil {
		return nil, ErrAuthFileInvalid
	}
	if p.ID == "codex" && auth.Email == "" {
		auth.Email = emailFromJWT(auth.IDToken)
	}
	if err := auth.Validate(p); err != nil {
		return nil, err
	}
	return auth, nil
}

func (a *Auth) Validate(p Provider) error {
	if p.ID == "" || a.Provider != p.ID || a.BaseURL != p.BaseURL || a.Format != p.Format {
		return ErrAuthFileInvalid
	}
	if IsSubscription(p.ID) {
		return a.validateSubscription()
	}
	return a.validateStatic(p)
}

func (a *Auth) validateSubscription() error {
	if strings.ContainsAny(a.AccessToken+a.AccountID, "\r\n") || a.APIKey != "" || len(a.ServiceAccount) != 0 || a.AccountID == "" || a.RefreshToken == "" || a.AccessToken == "" || a.ExpiresAt.IsZero() {
		return ErrAuthFileInvalid
	}
	return nil
}

func (a *Auth) validateStatic(p Provider) error {
	if a.AccessToken != "" || a.RefreshToken != "" || a.IDToken != "" || a.AccountID != "" {
		return ErrAuthFileInvalid
	}
	if p.ServiceAccount || len(a.ServiceAccount) > 0 {
		return a.validateServiceAccount(p)
	}
	if !p.Key || (p.KeyOnly && strings.TrimSpace(a.APIKey) == "") || strings.ContainsAny(a.APIKey, "\r\n") {
		return ErrAuthFileInvalid
	}
	return nil
}

// jwtClaims decodes the payload without verifying the signature.
func jwtClaims(token string, v any) error {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return errors.New("decode JWT: expected three parts")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || json.Unmarshal(payload, v) != nil {
		return errors.New("decode JWT: invalid claims")
	}
	return nil
}

// emailFromJWT is display only, so a token that does not decode gives no email.
func emailFromJWT(token string) string {
	var claims struct {
		Email string `json:"email"`
	}
	_ = jwtClaims(token, &claims)
	return claims.Email
}

type authValues struct {
	provider, keyHeader string
	access, account     string
	refresh             string
	apiKey              string
	serviceAccount      json.RawMessage
	expires             time.Time
	secrets             []string
	exchanges           uint64
}

func (a *Auth) credentials() authValues {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.values()
}

func (a *Auth) values() authValues {
	return authValues{provider: a.Provider, keyHeader: a.keyHeader, access: a.AccessToken, refresh: a.RefreshToken, account: a.AccountID, apiKey: a.APIKey, expires: a.ExpiresAt,
		serviceAccount: append(json.RawMessage(nil), a.ServiceAccount...),
		secrets:        a.secrets(), exchanges: a.exchanges}
}

// Revision identifies only credentials, not public profile changes.
func (a *Auth) Revision() string { return a.credentials().revision() }

func (v authValues) setHeaders(h http.Header) {
	if IsSubscription(v.provider) {
		h.Set("Authorization", "Bearer "+v.access)
		if v.provider == "codex" {
			h.Set("ChatGPT-Account-ID", v.account)
		}
		return
	}
	if v.apiKey == "" {
		return
	}
	if v.keyHeader != "" {
		h.Set(v.keyHeader, v.apiKey)
		return
	}
	h.Set("Authorization", "Bearer "+v.apiKey)
}

func (a *Auth) secretValues() []string {
	a.mu.Lock()
	secrets := a.secrets()
	a.mu.Unlock()
	a.tokenMu.Lock()
	secrets = append(secrets, a.token)
	a.tokenMu.Unlock()
	return secrets
}

// A concurrent token exchange counts toward this request's single refresh.
func (a *Auth) refreshIfCurrent(ctx context.Context, client *Client, sent authValues) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.exchanges != sent.exchanges {
		return true, nil
	}
	if a.values().revision() != sent.revision() {
		return false, nil
	}
	return true, authRejection(a.refresh(ctx, client), a.values())
}

func (a *Auth) refresh(ctx context.Context, client *Client) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}

	// Every process sharing this file waits here, so a rotating refresh token is exchanged once.
	release, err := fileio.LockFile(ctx, filepath.Join(filepath.Dir(a.path), "accounts.lock"), true)
	if err != nil {
		return fmt.Errorf("lock authentication refresh: %w", err)
	}
	defer func() { err = errors.Join(err, release()) }()
	sent := a.values()
	defer func() { err = authRejection(err, sent) }()
	if adopted, err := a.adoptFileRefresh(sent.revision()); err != nil || adopted {
		return err
	}
	next := &Auth{Provider: a.Provider, AccessToken: a.AccessToken, RefreshToken: a.RefreshToken, IDToken: a.IDToken, AccountID: a.AccountID, Email: a.Email, path: a.path}
	config := subscriptions[a.Provider]
	body, _ := json.Marshal(map[string]string{"grant_type": "refresh_token", "client_id": config.ClientID, "refresh_token": next.RefreshToken})
	agent := ""
	if a.Provider == "claude" {
		agent = claudeUserAgent(client.version)
	}
	token, err := exchangeTokens(ctx, client.http, config.TokenURL, "application/json", bytes.NewReader(body), agent, 3600)
	if err != nil {
		return err
	}
	if a.Provider == "claude" && token.Account.UUID != "" && token.Account.UUID != a.AccountID {
		return &ErrProviderRejected{Body: "refreshed account does not match login"}
	}
	a.exchanges++
	if token.RefreshToken == "" {
		token.RefreshToken = next.RefreshToken
	}
	if token.IDToken == "" {
		token.IDToken = next.IDToken
	}
	next.AccessToken, next.RefreshToken, next.IDToken = token.AccessToken, token.RefreshToken, token.IDToken
	next.ExpiresAt = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
	if err := next.Save(next.path); err != nil {
		return &ErrProviderRejected{Body: "cannot persist refreshed authentication; run theora login <provider>", Cause: err}
	}
	return a.adopt(next)
}

// Refresh-token-only login replacements must also supersede an in-flight exchange.
func (a *Auth) adoptFileRefresh(sent string) (bool, error) {
	current, err := LoadAuth(a.path, Provider{ID: a.Provider})
	if err != nil {
		return false, &ErrProviderRejected{Body: "cannot read authentication before saving refresh; run theora login <provider>", Cause: err}
	}
	return current.Revision() != sent, a.adopt(current)
}

func (a *Auth) adopt(next *Auth) error {
	if next.AccountID != a.AccountID {
		return ErrAuthFileInvalid
	}
	a.AccessToken, a.RefreshToken, a.IDToken = next.AccessToken, next.RefreshToken, next.IDToken
	a.AccountID, a.ExpiresAt = next.AccountID, next.ExpiresAt
	a.Email = next.Email
	return nil
}

type tokenResponse struct {
	Account struct {
		UUID  string `json:"uuid"`
		Email string `json:"email_address"`
	} `json:"account"`
	status       int
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

type tokenRefused struct {
	Status int
	Code   string
}

func (e *tokenRefused) Error() string { return "token exchange rejected" + e.Code }

type tokenInvalid struct {
	Status int
	Body   string
}

func (e *tokenInvalid) Error() string { return e.Body }

// OAuth deliberately treats every exchange failure as rejected credentials.
func exchangeTokens(ctx context.Context, client *http.Client, endpoint, contentType string, body io.Reader, agent string, defaultExpiresIn int64) (tokenResponse, error) {
	token, err := postToken(ctx, client, endpoint, contentType, body, agent, defaultExpiresIn)
	if err == nil {
		return token, nil
	}
	if ctx.Err() != nil {
		return token, ctx.Err()
	}
	status, message := token.status, "token exchange failed"
	if status >= 200 && status < 300 {
		message = "invalid token response"
	}
	if status != 0 && (status < 200 || status >= 300) {
		message = "token exchange rejected"
	}
	if refused, ok := errors.AsType[*tokenRefused](err); ok {
		status, message = refused.Status, refused.Error()
	}
	if invalid, ok := errors.AsType[*tokenInvalid](err); ok {
		status, message = invalid.Status, invalid.Error()
	}
	return token, &ErrProviderRejected{Status: status, Body: message + "; run theora login <provider>"}
}

// Records transport facts without retaining an upstream body or choosing an auth policy.
func postToken(ctx context.Context, client *http.Client, endpoint, contentType string, body io.Reader, agent string, defaultExpiresIn int64) (tokenResponse, error) {
	token := tokenResponse{ExpiresIn: defaultExpiresIn}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return token, &tokenInvalid{Body: "invalid token endpoint"}
	}

	req.Header.Set("Content-Type", contentType)
	if agent != "" {
		req.Header.Set("User-Agent", agent)
	}
	// A credential assertion must never follow a redirect, including 307/308.
	transport := *client
	transport.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := transport.Do(req)
	if err != nil {
		return token, err
	}
	defer resp.Body.Close()
	token.status = resp.StatusCode
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil {
		return token, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return token, &tokenRefused{Status: resp.StatusCode, Code: oauthErrorCode(bytes.NewReader(data))}
	}
	if len(data) > 1<<20 || json.Unmarshal(data, &token) != nil {
		return token, &tokenInvalid{Status: resp.StatusCode, Body: "invalid token response"}
	}
	if token.AccessToken == "" || token.ExpiresIn <= 0 || token.ExpiresIn > int64((1<<63-1)/time.Second) {
		return token, &tokenInvalid{Status: resp.StatusCode, Body: "incomplete token response"}
	}
	return token, nil
}

// Only the bounded OAuth identifier is safe to retain; descriptions may contain secrets.
func oauthErrorCode(body io.Reader) string {
	var response struct {
		Error string `json:"error"`
	}
	data, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil || json.Unmarshal(data, &response) != nil || len(response.Error) == 0 || len(response.Error) > 64 {
		return ""
	}
	for _, c := range response.Error {
		if (c < 'a' || c > 'z') && c != '_' {
			return ""
		}
	}
	return " (" + response.Error + ")"
}

func (auth *Auth) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create authentication directory: %w", err)
	}
	data, err := json.Marshal(auth)
	if err != nil {
		return fmt.Errorf("write authentication: %w", err)
	}
	if err := fileio.WriteFile(path, append(data, '\n'), 0600); err != nil {
		return fmt.Errorf("replace authentication: %w", err)
	}
	return nil
}
