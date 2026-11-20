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
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

const oauthClientID = "app_EMoamEEZ73f0CkXaXp7hrann"
const defaultTokenURL = "https://auth.openai.com/oauth/token"
const defaultAuthorizeURL = "https://auth.openai.com/oauth/authorize"

const lockPollInterval = 100 * time.Millisecond

var (
	ErrNotLoggedIn      = errors.New("not logged in; run theora login")
	ErrAuthFileInvalid  = errors.New("authentication file is invalid")
	ErrAccountIDMissing = errors.New("account_id_missing")
)

// Once shared with a Client, exported fields must not be modified directly.
type Auth struct {
	Provider        string          `json:"provider"`
	UserAgent       string          `json:"user_agent,omitempty"`
	APIKey          string          `json:"api_key,omitempty"`
	WorkspaceID     string          `json:"workspace_id,omitempty"`
	AccessToken     string          `json:"access_token"`
	RefreshToken    string          `json:"refresh_token"`
	IDToken         string          `json:"id_token,omitempty"`
	AccountID       string          `json:"account_id,omitempty"`
	Email           string          `json:"email,omitempty"`
	ExpiresAt       time.Time       `json:"expires_at"`
	ServiceAccount  json.RawMessage `json:"service_account,omitempty"`
	tokenMu         sync.Mutex
	token, tokenFor string
	tokenUntil      time.Time
	path            string
	mu              sync.Mutex
	exchanges       uint64 // Reload leaves this unchanged
}

func (a *Auth) DisplayName(key string) string {
	if a == nil {
		return key
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.ServiceAccount) > 0 {
		sa, _ := parseServiceAccount(a.ServiceAccount)
		return sa.ClientEmail
	}
	if a.Email != "" {
		return a.Email
	}
	if a.AccountID != "" {
		return a.AccountID
	}
	if a.APIKey != "" && len(a.APIKey) >= 20 {
		return lang.Text(lang.Current(), "API 키 …") + a.APIKey[len(a.APIKey)-4:]
	}
	return key
}

// IsAPIKey reports static credentials: an API key or a service account, without login/refresh.
func (a *Auth) IsAPIKey() bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.values().key()
}

func LoadAuth(path string) (*Auth, error) {
	data, err := fileio.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotLoggedIn
	}
	if err != nil {
		return nil, fmt.Errorf("read authentication file: %w", err)
	}
	auth := &Auth{path: path}
	if json.Unmarshal(data, auth) != nil {
		return nil, ErrAuthFileInvalid
	}
	if auth.Provider == "" {
		auth.Provider = "codex"
	}
	if auth.Email == "" && (auth.Provider == "codex" || auth.Provider == "xai") {
		auth.Email, _ = EmailFromJWT(auth.IDToken)
	}
	if err := auth.validate(); err != nil {
		return nil, err
	}
	return auth, nil
}

func (a *Auth) validate() error {
	provider, ok := ProviderByID(a.Provider)
	if !ok || (a.WorkspaceID != "" && a.Provider != "claude") {
		return ErrAuthFileInvalid
	}
	if provider.ServiceAccount || len(a.ServiceAccount) > 0 {
		return a.validateServiceAccount(provider)
	}
	return a.validateTokens(provider)
}

func (a *Auth) validateTokens(provider Provider) error {
	if a.APIKey != "" {
		if !provider.Key || a.AccessToken != "" {
			return ErrAuthFileInvalid
		}
		return nil
	}
	if provider.KeyOnly {
		return ErrAuthFileInvalid
	}
	if a.AccessToken == "" || a.RefreshToken == "" || a.ExpiresAt.IsZero() ||
		(a.Provider == "codex" && a.AccountID == "") ||
		(a.Provider == "claude" && a.UserAgent == "") {
		return ErrAuthFileInvalid
	}
	return nil
}

// Does not verify the JWT signature.
func EmailFromJWT(token string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("decode email JWT: expected three parts")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", errors.New("decode email JWT: invalid payload encoding")
	}
	var claims struct {
		Email string `json:"email"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return "", errors.New("decode email JWT: invalid claims")
	}
	return claims.Email, nil
}

// Does not verify the JWT signature.
func AccountIDFromJWT(token string) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("decode account JWT: expected three parts")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", errors.New("decode account JWT: invalid payload encoding")
	}
	var claims struct {
		Auth struct {
			AccountID string `json:"chatgpt_account_id"`
		} `json:"https://api.openai.com/auth"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return "", errors.New("decode account JWT: invalid claims")
	}
	if claims.Auth.AccountID == "" {
		return "", ErrAccountIDMissing
	}
	return claims.Auth.AccountID, nil
}

type authValues struct {
	provider        string
	access, account string
	refresh         string
	apiKey          string
	serviceAccount  json.RawMessage
	workspace       string
	expires         time.Time
	secrets         []string
	exchanges       uint64
}

func (a *Auth) credentials() authValues {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.values()
}

func (a *Auth) values() authValues {
	return authValues{provider: a.Provider, access: a.AccessToken, refresh: a.RefreshToken, account: a.AccountID, apiKey: a.APIKey, workspace: a.WorkspaceID, expires: a.ExpiresAt,
		serviceAccount: append(json.RawMessage(nil), a.ServiceAccount...),
		secrets:        a.secrets(), exchanges: a.exchanges}
}

// Revision identifies only credentials, not public profile or user-agent changes.
func (a *Auth) Revision() string { return a.credentials().revision() }

func (v authValues) setHeaders(h http.Header) {
	h.Del("anthropic-workspace-id")
	h.Del("x-api-key")
	provider, _ := ProviderByID(v.provider)
	if v.apiKey != "" && v.workspace != "" {
		h.Set("anthropic-workspace-id", v.workspace)
	}
	if v.apiKey != "" && provider.KeyHeader != "" {
		h.Del("Authorization")
		h.Set(provider.KeyHeader, v.apiKey)
		return
	}
	token := v.access
	if v.apiKey != "" {
		token = v.apiKey
	}
	h.Set("Authorization", "Bearer "+token)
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

func LockFile(ctx context.Context, path string) (release func() error, err error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		release, acquired, err := TryLockFile(path)
		if err != nil || acquired {
			return release, err
		}
		if err := wait(ctx, lockPollInterval); err != nil {
			return nil, err
		}
	}
}

// A dead owner's OS lock dies with the process. The file stays on disk so owners never split between two files.
func TryLockFile(path string) (release func() error, acquired bool, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, false, err
	}
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, false, err
	}
	acquired, err = tryLockFile(lock)
	if err != nil || !acquired {
		return nil, false, errors.Join(err, lock.Close())
	}
	return func() error { return errors.Join(unlockFile(lock), lock.Close()) }, true, nil
}

// Persists rotated credentials before callers can see them.
func (a *Auth) Refresh(ctx context.Context, client *Client) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return authRejection(a.refresh(ctx, client), a.values())
}

// Reload alone does not spend the request's refresh chance.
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
	if a.values().key() {
		return nil
	}
	// Every process sharing this file waits here, so a rotating refresh token is exchanged once.
	release, err := LockFile(ctx, a.path+".lock")
	if err != nil {
		return fmt.Errorf("lock authentication refresh: %w", err)
	}
	defer func() { err = errors.Join(err, release()) }()
	sent := a.values()
	defer func() { err = authRejection(err, sent) }()
	if adopted, err := a.adoptFileRefresh(sent.revision()); err != nil || adopted {
		return err
	}
	next := &Auth{Provider: a.Provider, UserAgent: a.UserAgent, AccessToken: a.AccessToken, RefreshToken: a.RefreshToken, IDToken: a.IDToken, AccountID: a.AccountID, Email: a.Email, path: a.path}
	endpoint, contentType, body, headers, err := next.refreshRequest(client.opts.TokenURL)
	if err != nil {
		return err
	}
	token, err := exchangeTokens(ctx, client.http, endpoint, contentType, body, headers, 3600)
	if err != nil {
		return err
	}
	a.exchanges++
	if token.RefreshToken == "" {
		token.RefreshToken = next.RefreshToken
	}
	if token.IDToken == "" {
		token.IDToken = next.IDToken
	}
	next.AccessToken, next.RefreshToken, next.IDToken = token.AccessToken, token.RefreshToken, token.IDToken
	next.ExpiresAt = client.opts.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
	// A login that landed during the exchange replaces its result.
	if adopted, err := a.adoptFileRefresh(sent.revision()); err != nil || adopted {
		return err
	}
	next.UserAgent = a.UserAgent
	if err := saveAuth(next); err != nil {
		return &ErrProviderRejected{Body: "cannot persist refreshed authentication; run theora login", Cause: err}
	}
	return a.adopt(next)
}

// Refresh-token-only login replacements must also supersede an in-flight exchange.
func (a *Auth) adoptFileRefresh(sent string) (bool, error) {
	current, err := LoadAuth(a.path)
	if err != nil {
		return false, &ErrProviderRejected{Body: "cannot read authentication before saving refresh; run theora login", Cause: err}
	}
	return current.Revision() != sent, a.adopt(current)
}

func (a *Auth) refreshRequest(endpoint string) (string, string, io.Reader, http.Header, error) {
	clientID, defaultURL := oauthClientID, defaultTokenURL
	contentType := "application/json"
	headers := make(http.Header)
	switch a.Provider {
	case "", "codex":
	case "claude":
		clientID, defaultURL = "9d1c250a-e61b-44d9-88ed-5944d1962f5e", "https://platform.claude.com/v1/oauth/token"
		headers.Set("User-Agent", a.UserAgent)
	case "xai":
		clientID, defaultURL = "b1a00492-073a-47ea-816f-4c329264a828", "https://auth.x.ai/oauth2/token"
		contentType = "application/x-www-form-urlencoded"
		headers.Set("Accept", "application/json")
	default:
		return "", "", nil, nil, &ErrProviderRejected{Body: "unsupported authentication provider"}
	}
	if endpoint == "" {
		endpoint = defaultURL
	}
	fields := map[string]string{"grant_type": "refresh_token", "client_id": clientID, "refresh_token": a.RefreshToken}
	if a.Provider == "xai" {
		form := url.Values{}
		for key, value := range fields {
			form.Set(key, value)
		}
		return endpoint, contentType, strings.NewReader(form.Encode()), headers, nil
	}
	body, _ := json.Marshal(fields)
	return endpoint, contentType, bytes.NewReader(body), headers, nil
}

// Adopts a changed login file into this Auth so shared Clients keep the same pointer.
func (a *Auth) Reload() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	next, err := LoadAuth(a.path)
	if err != nil {
		return err
	}
	return a.adopt(next)
}

func (a *Auth) adopt(next *Auth) error {
	if (next.Provider != a.Provider && !(a.Provider == "" && next.Provider == "codex")) || next.values().key() != a.values().key() {
		return ErrAuthFileInvalid
	}
	a.AccessToken, a.RefreshToken, a.IDToken = next.AccessToken, next.RefreshToken, next.IDToken
	a.AccountID, a.UserAgent, a.ExpiresAt = next.AccountID, next.UserAgent, next.ExpiresAt
	a.Email, a.APIKey, a.WorkspaceID = next.Email, next.APIKey, next.WorkspaceID
	a.ServiceAccount = append(json.RawMessage(nil), next.ServiceAccount...)
	return nil
}

// Same mutex as refresh and Reload.
func (a *Auth) CurrentUserAgent() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.UserAgent
}

type tokenResponse struct {
	status  int
	Account struct {
		UUID  string `json:"uuid"`
		Email string `json:"email_address"`
	} `json:"account"`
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
func exchangeTokens(ctx context.Context, client *http.Client, endpoint, contentType string, body io.Reader, headers http.Header, defaultExpiresIn int64) (tokenResponse, error) {
	token, err := postToken(ctx, client, endpoint, contentType, body, headers, defaultExpiresIn)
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
	var refused *tokenRefused
	var invalid *tokenInvalid
	if errors.As(err, &refused) {
		status, message = refused.Status, refused.Error()
	}
	if errors.As(err, &invalid) {
		status, message = invalid.Status, invalid.Error()
	}
	return token, &ErrProviderRejected{Status: status, Body: message + "; run theora login"}
}

// Records transport facts without retaining an upstream body or choosing an auth policy.
func postToken(ctx context.Context, client *http.Client, endpoint, contentType string, body io.Reader, headers http.Header, defaultExpiresIn int64) (tokenResponse, error) {
	token := tokenResponse{ExpiresIn: defaultExpiresIn}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return token, &tokenInvalid{Body: "invalid token endpoint"}
	}
	for key, values := range headers {
		req.Header[key] = values
	}
	req.Header.Set("Content-Type", contentType)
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

func saveAuth(auth *Auth) error {
	if err := os.MkdirAll(filepath.Dir(auth.path), 0700); err != nil {
		return fmt.Errorf("create authentication directory: %w", err)
	}
	data, err := json.Marshal(auth)
	if err != nil {
		return fmt.Errorf("write authentication: %w", err)
	}
	if err := fileio.WriteFile(auth.path, append(data, '\n'), 0600); err != nil {
		return fmt.Errorf("replace authentication: %w", err)
	}
	return nil
}

func Logout(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete authentication: %w", err)
	}
	return nil
}
