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
)

const oauthClientID = "app_EMoamEEZ73f0CkXaXp7hrann"
const defaultTokenURL = "https://auth.openai.com/oauth/token"
const defaultAuthorizeURL = "https://auth.openai.com/oauth/authorize"

// lockPollInterval is how often a waiting owner retries the OS file lock.
const lockPollInterval = 100 * time.Millisecond

var (
	ErrNotLoggedIn      = errors.New("not logged in; run theora login")
	ErrAuthFileInvalid  = errors.New("authentication file is invalid")
	ErrAccountIDMissing = errors.New("account_id_missing")
)

// Auth holds credentials read from Theora's own authentication file.
// Once shared with a Client, its exported fields must not be modified directly.
type Auth struct {
	Provider     string    `json:"provider"`
	UserAgent    string    `json:"user_agent,omitempty"`
	APIKey       string    `json:"api_key,omitempty"`
	WorkspaceID  string    `json:"workspace_id,omitempty"`
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	IDToken      string    `json:"id_token,omitempty"`
	AccountID    string    `json:"account_id,omitempty"`
	Email        string    `json:"email,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
	path         string
	mu           sync.Mutex
	exchanges    uint64 // successful token exchanges; Reload leaves this unchanged
}

// DisplayName selects the first available email, account ID, or account key.
func (a *Auth) DisplayName(key string) string {
	if a == nil {
		return key
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Email != "" {
		return a.Email
	}
	if a.AccountID != "" {
		return a.AccountID
	}
	if a.APIKey != "" && len(a.APIKey) >= 20 {
		return "API 키 …" + a.APIKey[len(a.APIKey)-4:]
	}
	return key
}

// IsAPIKey distinguishes API key credentials from OAuth tokens.
func (a *Auth) IsAPIKey() bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.APIKey != ""
}

func LoadAuth(path string) (*Auth, error) {
	data, err := os.ReadFile(path)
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

// AccountIDFromJWT extracts an account claim; it does not verify JWT signatures.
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
	apiKey          string
	workspace       string
	expires         time.Time
	secrets         []string
	exchanges       uint64
}

func (a *Auth) credentials() authValues {
	a.mu.Lock()
	defer a.mu.Unlock()
	return authValues{provider: a.Provider, access: a.AccessToken, account: a.AccountID, apiKey: a.APIKey, workspace: a.WorkspaceID, expires: a.ExpiresAt,
		secrets: []string{a.AccessToken, a.RefreshToken, a.IDToken, a.APIKey}, exchanges: a.exchanges}
}

// setHeaders applies the credentials captured for this request.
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
	defer a.mu.Unlock()
	return []string{a.AccessToken, a.RefreshToken, a.IDToken, a.APIKey}
}

// LockFile holds path's exclusive OS lock until release runs. Callers share it
// across processes so a refresh exchange happens once and a dead owner's lock
// disappears with its process. The file stays on disk so owners never split
// between two files.
func LockFile(ctx context.Context, path string) (release func() error, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, errors.Join(err, lock.Close())
		}
		acquired, err := tryLockFile(lock)
		if err != nil {
			return nil, errors.Join(err, lock.Close())
		}
		if acquired {
			return func() error { return errors.Join(unlockFile(lock), lock.Close()) }, nil
		}
		if err := wait(ctx, lockPollInterval); err != nil {
			return nil, errors.Join(err, lock.Close())
		}
	}
}

// Refresh rotates and persists credentials before exposing them to callers.
func (a *Auth) Refresh(ctx context.Context, client *Client) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.refresh(ctx, client)
}

// refreshIfCurrent reports whether this request used an exchange (its own or
// another request's). Reload alone does not spend the request's refresh chance.
func (a *Auth) refreshIfCurrent(ctx context.Context, client *Client, sent authValues) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.exchanges != sent.exchanges {
		return true, nil
	}
	if a.AccessToken != sent.access {
		return false, nil
	}
	return true, a.refresh(ctx, client)
}

func (a *Auth) refresh(ctx context.Context, client *Client) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a.APIKey != "" {
		return nil
	}
	next := &Auth{Provider: a.Provider, UserAgent: a.UserAgent, AccessToken: a.AccessToken, RefreshToken: a.RefreshToken, IDToken: a.IDToken, AccountID: a.AccountID, Email: a.Email, path: a.path}
	endpoint, contentType, body, headers, err := next.refreshRequest(client.opts.TokenURL)
	if err != nil {
		return err
	}
	// Every process that shares this file waits here, so a rotating refresh
	// token is exchanged once and a dead owner's lock dies with it.
	release, err := LockFile(ctx, a.path+".lock")
	if err != nil {
		return fmt.Errorf("lock authentication refresh: %w", err)
	}
	defer func() { err = errors.Join(err, release()) }()
	sent := next.AccessToken
	if adopted, err := a.adoptFileRefresh(sent); err != nil || adopted {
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
	if adopted, err := a.adoptFileRefresh(sent); err != nil || adopted {
		return err
	}
	if err := saveAuth(next); err != nil {
		return &ErrProviderRejected{Body: "cannot persist refreshed authentication; run theora login", Cause: err}
	}
	return a.adopt(next)
}

// adoptFileRefresh accepts the file's credentials when they differ from the
// access token this request sent, which means an earlier refresh or login
// already replaced them. Comparing access tokens also covers providers that
// return no new refresh token, where the refresh token stays the same.
func (a *Auth) adoptFileRefresh(sent string) (bool, error) {
	current, err := LoadAuth(a.path)
	if err != nil {
		return false, &ErrProviderRejected{Body: "cannot read authentication before saving refresh; run theora login", Cause: err}
	}
	if current.AccessToken == sent {
		return false, nil
	}
	return true, a.adopt(current)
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

// Reload accepts a changed login file without replacing the shared Auth.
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
	if next.Provider != a.Provider && !(a.Provider == "" && next.Provider == "codex") {
		return ErrAuthFileInvalid
	}
	a.AccessToken, a.RefreshToken, a.IDToken = next.AccessToken, next.RefreshToken, next.IDToken
	a.AccountID, a.UserAgent, a.ExpiresAt = next.AccountID, next.UserAgent, next.ExpiresAt
	a.Email, a.APIKey, a.WorkspaceID = next.Email, next.APIKey, next.WorkspaceID
	return nil
}

// CurrentUserAgent reads the value under the same mutex as refresh and Reload.
func (a *Auth) CurrentUserAgent() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.UserAgent
}

type tokenResponse struct {
	Account struct {
		UUID  string `json:"uuid"`
		Email string `json:"email_address"`
	} `json:"account"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

func exchangeTokens(ctx context.Context, client *http.Client, endpoint, contentType string, body io.Reader, headers http.Header, defaultExpiresIn int64) (tokenResponse, error) {
	token := tokenResponse{ExpiresIn: defaultExpiresIn}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return token, &ErrProviderRejected{Body: "invalid token endpoint; run theora login"}
	}
	for key, values := range headers {
		req.Header[key] = values
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return token, ctx.Err()
		}
		return token, &ErrProviderRejected{Body: "token exchange failed; run theora login"}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return token, &ErrProviderRejected{Status: resp.StatusCode, Body: "token exchange rejected; run theora login"}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if ctx.Err() != nil {
		return token, ctx.Err()
	}
	if err != nil || json.Unmarshal(data, &token) != nil {
		return token, &ErrProviderRejected{Status: resp.StatusCode, Body: "invalid token response; run theora login"}
	}
	if token.AccessToken == "" || token.ExpiresIn <= 0 || token.ExpiresIn > int64((1<<63-1)/time.Second) {
		return token, &ErrProviderRejected{Status: resp.StatusCode, Body: "incomplete token response; run theora login"}
	}
	return token, nil
}

func saveAuth(auth *Auth) error {
	if err := os.MkdirAll(filepath.Dir(auth.path), 0700); err != nil {
		return fmt.Errorf("create authentication directory: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(auth.path), ".codex-auth-*")
	if err != nil {
		return fmt.Errorf("create authentication temporary file: %w", err)
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := file.Chmod(0600); err != nil {
		return fmt.Errorf("set authentication permissions: %w", err)
	}
	if err := json.NewEncoder(file).Encode(auth); err != nil {
		return fmt.Errorf("write authentication: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("flush authentication: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close authentication: %w", err)
	}
	if err := os.Rename(file.Name(), auth.path); err != nil {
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
