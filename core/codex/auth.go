package codex

import (
	"context"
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
)

var (
	ErrNotLoggedIn     = errors.New("not logged in; run theora login <provider>")
	ErrAuthFileInvalid = errors.New("authentication file is invalid")
)

// Static credentials are immutable. Only Vertex caches a short-lived bearer in memory.
type Auth struct {
	Provider       string          `json:"provider"`
	APIKey         string          `json:"api_key,omitempty"`
	ServiceAccount json.RawMessage `json:"service_account,omitempty"`
	// The profile may be shared by homes with different endpoints for the same ID.
	BaseURL    string `json:"base_url,omitempty"`
	Format     string `json:"format,omitempty"`
	keyHeader  string
	tokenMu    sync.Mutex
	token      string
	tokenUntil time.Time
}

func LoadAuth(path string, p Provider) (*Auth, error) {
	data, err := fileio.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotLoggedIn
	}
	if err != nil {
		return nil, fmt.Errorf("read authentication file: %w", err)
	}
	auth := &Auth{keyHeader: p.KeyHeader}
	if json.Unmarshal(data, auth) != nil {
		return nil, ErrAuthFileInvalid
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
	if p.ServiceAccount || len(a.ServiceAccount) > 0 {
		return a.validateServiceAccount(p)
	}
	if !p.Key || (p.KeyOnly && strings.TrimSpace(a.APIKey) == "") || strings.ContainsAny(a.APIKey, "\r\n") {
		return ErrAuthFileInvalid
	}
	return nil
}

type authValues struct {
	apiKey, keyHeader string
	serviceAccount    json.RawMessage
	secrets           []string
}

func (a *Auth) credentials() authValues {
	return authValues{apiKey: a.APIKey, keyHeader: a.keyHeader, serviceAccount: a.ServiceAccount, secrets: a.secrets()}
}

func (a *Auth) Revision() string { return a.credentials().revision() }

func (v authValues) setHeaders(h http.Header) {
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
	a.tokenMu.Lock()
	defer a.tokenMu.Unlock()
	return append(a.secrets(), a.token)
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int64  `json:"expires_in"`
}

type tokenRefused struct{ Status int }

func (e *tokenRefused) Error() string { return "service account token exchange rejected" }

type tokenInvalid struct{ Status int }

func (e *tokenInvalid) Error() string { return "invalid service account token response" }

func postToken(ctx context.Context, client *http.Client, body io.Reader) (tokenResponse, error) {
	token := tokenResponse{ExpiresIn: 3600}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, serviceTokenURL, body)
	if err != nil {
		return token, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// A credential assertion must never follow a redirect, including 307/308.
	transport := *client
	transport.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := transport.Do(req)
	if err != nil {
		return token, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return token, &tokenRefused{resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil {
		return token, err
	}
	if len(data) > 1<<20 || json.Unmarshal(data, &token) != nil || token.AccessToken == "" || token.ExpiresIn <= 0 || token.ExpiresIn > int64((1<<63-1)/time.Second) {
		return token, &tokenInvalid{resp.StatusCode}
	}
	return token, nil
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
