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
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	IDToken      string    `json:"id_token,omitempty"`
	AccountID    string    `json:"account_id,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
	path         string
	mu           sync.Mutex
	refreshWait  chan struct{}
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
	if auth.AccessToken == "" || auth.RefreshToken == "" || auth.ExpiresAt.IsZero() ||
		(auth.Provider == "codex" && auth.AccountID == "") ||
		(auth.Provider == "claude" && auth.UserAgent == "") {
		return nil, ErrAuthFileInvalid
	}
	return auth, nil
}

// AccountIDFromJWT extracts an account claim; it does not verify JWT signatures.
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

func (a *Auth) credentials() (string, string, time.Time, []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.AccessToken, a.AccountID, a.ExpiresAt, []string{a.AccessToken, a.RefreshToken, a.IDToken}
}

func (a *Auth) secretValues() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return []string{a.AccessToken, a.RefreshToken, a.IDToken}
}

// Refresh rotates and persists credentials before exposing them to callers.
func (a *Auth) Refresh(ctx context.Context, client *Client) error {
	if err := a.beginRefresh(ctx); err != nil {
		return err
	}
	defer func() { <-a.refreshWait }()
	a.mu.Lock()
	next := &Auth{Provider: a.Provider, UserAgent: a.UserAgent, AccessToken: a.AccessToken, RefreshToken: a.RefreshToken, IDToken: a.IDToken, AccountID: a.AccountID, path: a.path}
	a.mu.Unlock()
	endpoint, contentType, body, headers, err := next.refreshRequest(client.opts.TokenURL)
	if err != nil {
		return err
	}
	token, err := exchangeTokens(ctx, client.http, endpoint, contentType, body, headers, 3600)
	if err != nil {
		return err
	}
	if token.RefreshToken == "" {
		token.RefreshToken = next.RefreshToken
	}
	if token.IDToken == "" {
		token.IDToken = next.IDToken
	}
	next.AccessToken, next.RefreshToken, next.IDToken = token.AccessToken, token.RefreshToken, token.IDToken
	next.ExpiresAt = client.opts.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
	if err := saveAuth(next); err != nil {
		return &ErrProviderRejected{Body: "cannot persist refreshed authentication; run theora login"}
	}
	a.mu.Lock()
	a.AccessToken, a.RefreshToken, a.IDToken, a.ExpiresAt = next.AccessToken, next.RefreshToken, next.IDToken, next.ExpiresAt
	a.mu.Unlock()
	return nil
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

func (a *Auth) beginRefresh(ctx context.Context) error {
	a.mu.Lock()
	if a.refreshWait == nil {
		a.refreshWait = make(chan struct{}, 1)
	}
	gate := a.refreshWait
	a.mu.Unlock()
	select {
	case gate <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type tokenResponse struct {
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
