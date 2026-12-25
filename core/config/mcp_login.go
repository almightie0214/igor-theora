package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"golang.org/x/oauth2"
)

var (
	// ErrMCPLogin means the server asked for OAuth and nobody has logged in.
	ErrMCPLogin = lang.Errorf("로그인 필요")
	// ErrMCPToken means the server asked for OAuth, and where one logs in takes no program that it does not know.
	ErrMCPToken = lang.Errorf("토큰 필요")
	// ErrMCPRelogin means the saved login stopped working.
	ErrMCPRelogin = lang.Errorf("다시 로그인 필요")
)

// MCPLogin is one URL server's client registration and tokens in secrets/mcp-oauth/<server>.json.
// URL is the address the tokens were issued for; another address never receives them.
// Every process changing a login file holds secrets/mcp-oauth.lock, so a rotating refresh token is
// spent once. The lock file stays for the profile's life: one removed while held would split the lock.
type MCPLogin struct {
	path string
	// turn lets one caller at a time refresh; waiting for it follows the caller's context.
	turn         chan struct{}
	URL          string           `json:"url"`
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

func lockPath(path string) string { return filepath.Dir(path) + ".lock" }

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
		return nil, lang.Errorf("로그인 정보를 읽을 수 없음: %s", filepath.Base(path))
	}
	if l == nil || l.URL != s.URL {
		return nil, nil
	}
	return l, nil
}

func loadLogin(path string) (*MCPLogin, error) {
	l := &MCPLogin{path: path, turn: make(chan struct{}, 1)}
	_, err := fileio.ReadJSON(path, l, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return l, err
}

// SaveMCPLogin records a finished login for the address it was made against, if still says,
// once the lock is held, that the login may land.
func SaveMCPLogin(ctx context.Context, profile, name, address string, c *oauth2.Config, token *oauth2.Token, still func() bool) (_ *MCPLogin, err error) {
	path, err := mcpLoginPath(profile, name)
	if err != nil {
		return nil, err
	}
	l := &MCPLogin{path: path, turn: make(chan struct{}, 1), URL: address, ClientID: c.ClientID, ClientSecret: c.ClientSecret,
		AuthURL: c.Endpoint.AuthURL, TokenURL: c.Endpoint.TokenURL, AuthStyle: c.Endpoint.AuthStyle, Scopes: c.Scopes, RedirectURL: c.RedirectURL, Grant: token}
	release, err := fileio.LockFile(ctx, lockPath(path), true)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, release()) }()
	if !still() {
		return nil, lang.Errorf("로그인이 취소됨")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	return l, l.write()
}

func (l *MCPLogin) write() error {
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return fileio.WriteFile(l.path, data, 0600)
}

// LoggedIn reports whether the login still holds a token.
func (l *MCPLogin) LoggedIn() bool {
	l.turn <- struct{}{}
	defer func() { <-l.turn }()
	return l.Grant != nil
}

type loginSource struct {
	l   *MCPLogin
	ctx context.Context
}

func (s loginSource) Token() (*oauth2.Token, error) { return s.l.token(s.ctx, "") }

// Source is the token source of one connection; a refresh ends with ctx.
func (l *MCPLogin) Source(ctx context.Context) oauth2.TokenSource { return loginSource{l, ctx} }

// Rejected answers the server refusing the access token sent: a newer token saved by any
// process is used as it is, otherwise the login refreshes once.
func (l *MCPLogin) Rejected(ctx context.Context, sent string) error {
	_, err := l.token(ctx, sent)
	return err
}

// token returns an access token other than rejected, refreshing through the token endpoint.
// Only the authorization server turning the refresh token down clears it; a failure to answer keeps it.
func (l *MCPLogin) token(ctx context.Context, rejected string) (_ *oauth2.Token, err error) {
	select {
	case l.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
	defer func() { <-l.turn }()
	if usable(l.Grant, rejected) {
		return l.Grant, nil
	}
	release, err := fileio.LockFile(ctx, lockPath(l.path), true)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, release()) }()
	// Another process may have refreshed, logged in again or been refused since this file was read.
	saved, err := loadLogin(l.path)
	if err != nil || saved == nil || saved.URL != l.URL || saved.Grant == nil {
		l.Grant = nil
		return nil, errors.Join(ErrMCPRelogin, err)
	}
	saved.turn = l.turn
	*l = *saved
	if usable(l.Grant, rejected) {
		return l.Grant, nil
	}
	if l.Grant.RefreshToken == "" {
		return nil, l.clear()
	}
	c := oauth2.Config{ClientID: l.ClientID, ClientSecret: l.ClientSecret, RedirectURL: l.RedirectURL, Scopes: l.Scopes,
		Endpoint: oauth2.Endpoint{AuthURL: l.AuthURL, TokenURL: l.TokenURL, AuthStyle: l.AuthStyle}}
	fresh, err := c.TokenSource(context.WithValue(ctx, oauth2.HTTPClient, MCPClient), &oauth2.Token{RefreshToken: l.Grant.RefreshToken}).Token()
	if refused(err) {
		// The refusal stays text: the SDK would send a request without a token for a RetrieveError.
		return nil, fmt.Errorf("%w: %v", l.clear(), err)
	}
	if err != nil {
		return nil, lang.Errorf("토큰을 갱신하지 못함: %w", err)
	}
	l.Grant = fresh
	return fresh, l.write()
}

func usable(t *oauth2.Token, rejected string) bool {
	return t != nil && t.Valid() && t.AccessToken != rejected
}

// refused tells the authorization server turning a refresh token down from failing to answer.
func refused(err error) bool {
	e, ok := errors.AsType[*oauth2.RetrieveError](err)
	return ok && (e.ErrorCode == "invalid_grant" || e.Response != nil && (e.Response.StatusCode == 400 || e.Response.StatusCode == 401))
}

func (l *MCPLogin) clear() error {
	l.Grant = nil
	return errors.Join(ErrMCPRelogin, l.write())
}

// RemoveMCPLogin deletes a server's login file, and the folder once it is empty.
func RemoveMCPLogin(ctx context.Context, profile, name string) (err error) {
	path, err := mcpLoginPath(profile, name)
	if err != nil {
		return err
	}
	release, err := fileio.LockFile(ctx, lockPath(path), true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if left, err := os.ReadDir(filepath.Dir(path)); err == nil && len(left) == 0 {
		return os.Remove(filepath.Dir(path))
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// MoveMCPLogin keeps a login when its server is renamed.
func MoveMCPLogin(ctx context.Context, profile, from, to string) (err error) {
	old, err := mcpLoginPath(profile, from)
	if err != nil {
		return err
	}
	path, err := mcpLoginPath(profile, to)
	if err != nil {
		return err
	}
	release, err := fileio.LockFile(ctx, lockPath(path), true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	if err := fileio.Rename(old, path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// SweepSecrets runs when the console starts. It reclaims the atomic writes exited processes left
// in the secrets folders, then removes the logins no saved server can use: a server left
// mcp.json, took a fixed token or moved to another address outside the console.
func SweepSecrets(ctx context.Context, profile string) error {
	path, err := mcpLoginPath(profile, "")
	if err != nil {
		return err
	}
	logins := filepath.Dir(path)
	err = errors.Join(fileio.SweepWrites(filepath.Dir(logins)), fileio.SweepWrites(logins))
	servers, invalid := LoadMCP(profile)
	if _, unread := invalid["mcp.json"]; unread {
		return err
	}
	entries, readErr := os.ReadDir(logins)
	if !errors.Is(readErr, os.ErrNotExist) {
		err = errors.Join(err, readErr)
	}
	for _, e := range entries {
		name, login := strings.CutSuffix(e.Name(), ".json")
		if _, broken := invalid[name]; login && !broken && servers[name].Login == nil {
			err = errors.Join(err, RemoveMCPLogin(ctx, profile, name))
		}
	}
	return err
}
