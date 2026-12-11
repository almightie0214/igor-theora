package config

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
	"golang.org/x/oauth2"
)

var (
	// ErrMCPLogin means the server asked for OAuth and nobody has logged in.
	ErrMCPLogin = errors.New("로그인 필요")
	// ErrMCPRelogin means the saved login stopped working.
	ErrMCPRelogin = errors.New("다시 로그인 필요")
)

// MCPLogin is one URL server's client registration and tokens in secrets/mcp-oauth/<server>.json.
// A refused refresh or a rejected token leaves the registration without a token.
type MCPLogin struct {
	path         string
	mu           sync.Mutex
	ClientID     string           `json:"client_id"`
	ClientSecret string           `json:"client_secret,omitempty"`
	AuthURL      string           `json:"auth_url"`
	TokenURL     string           `json:"token_url"`
	AuthStyle    oauth2.AuthStyle `json:"auth_style"`
	Scopes       []string         `json:"scopes,omitempty"`
	RedirectURL  string           `json:"redirect_url"`
	Grant        *oauth2.Token    `json:"token,omitempty"`
}

func mcpLoginPath(profile, name string) (string, error) {
	dir, err := SecretsDir(profile)
	return filepath.Join(dir, "mcp-oauth", name+".json"), err
}

// A fixed token replaces the login, so only token-less URL servers read the file.
func readMCPLogin(profile, name string, s MCPServer) (*MCPLogin, error) {
	if s.URL == "" || s.Token != "" {
		return nil, nil
	}
	path, err := mcpLoginPath(profile, name)
	if err != nil {
		return nil, err
	}
	l, err := loadLogin(path)
	if err != nil {
		return nil, errors.New("로그인 정보를 읽을 수 없음: " + filepath.Base(path))
	}
	return l, nil
}

func loadLogin(path string) (*MCPLogin, error) {
	l := &MCPLogin{path: path}
	_, err := fileio.ReadJSON(path, l, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return l, err
}

// SaveMCPLogin records a finished login and returns it for the connection that made it.
func SaveMCPLogin(profile, name string, c *oauth2.Config, token *oauth2.Token) (*MCPLogin, error) {
	path, err := mcpLoginPath(profile, name)
	if err != nil {
		return nil, err
	}
	l := &MCPLogin{path: path, ClientID: c.ClientID, ClientSecret: c.ClientSecret, AuthURL: c.Endpoint.AuthURL, TokenURL: c.Endpoint.TokenURL,
		AuthStyle: c.Endpoint.AuthStyle, Scopes: c.Scopes, RedirectURL: c.RedirectURL, Grant: token}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	return l, l.save()
}

func (l *MCPLogin) save() error {
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return fileio.WriteFile(l.path, data, 0600)
}

// LoggedIn reports whether the login still holds a token.
func (l *MCPLogin) LoggedIn() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Grant != nil
}

// Forget drops a token the server rejected; the console then asks for a new login.
func (l *MCPLogin) Forget() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Grant = nil
	return l.save()
}

// Token refreshes through the token endpoint and keeps the newest token in the file.
func (l *MCPLogin) Token() (*oauth2.Token, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.Grant == nil {
		return nil, ErrMCPRelogin
	}
	if l.Grant.Valid() {
		return l.Grant, nil
	}
	c := oauth2.Config{ClientID: l.ClientID, ClientSecret: l.ClientSecret, RedirectURL: l.RedirectURL, Scopes: l.Scopes,
		Endpoint: oauth2.Endpoint{AuthURL: l.AuthURL, TokenURL: l.TokenURL, AuthStyle: l.AuthStyle}}
	token, err := c.TokenSource(context.Background(), l.Grant).Token()
	if _, refused := errors.AsType[*oauth2.RetrieveError](err); refused {
		// Another process may have spent the same refresh token first.
		if fresh, _ := loadLogin(l.path); fresh != nil && fresh.Grant != nil && fresh.Grant.RefreshToken != l.Grant.RefreshToken {
			l.Grant = fresh.Grant
			if fresh.Grant.Valid() {
				return fresh.Grant, nil
			}
		}
		l.Grant = nil
		return nil, errors.Join(ErrMCPRelogin, err, l.save())
	}
	if err != nil {
		return nil, err
	}
	l.Grant = token
	return token, l.save()
}

// RemoveMCPLogin deletes a server's login file, and the folder once it is empty.
func RemoveMCPLogin(profile, name string) error {
	path, err := mcpLoginPath(profile, name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(path)
	if left, err := os.ReadDir(dir); err == nil && len(left) == 0 {
		return os.Remove(dir)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// MoveMCPLogin keeps a login when its server is renamed.
func MoveMCPLogin(profile, from, to string) error {
	old, err := mcpLoginPath(profile, from)
	if err != nil {
		return err
	}
	path, err := mcpLoginPath(profile, to)
	if err != nil {
		return err
	}
	if err := fileio.Rename(old, path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
