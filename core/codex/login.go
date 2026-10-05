package codex

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

var (
	ErrPortInUse                = errors.New("1455 포트를 쓰는 프로세스를 종료하라")
	ErrStateMismatch            = errors.New("OAuth state mismatch")
	ErrLoginTimeout             = errors.New("login timed out")
	ErrAuthorizationCodeMissing = errors.New("OAuth authorization code missing")
	ErrAlreadyLoggedIn          = errors.New("authentication file already exists; run theora logout first")
)

type ErrProviderDenied struct{ Code string }

func (e *ErrProviderDenied) Error() string {
	return "OAuth provider denied login: " + safeDenialCode(e.Code)
}

type LoginOptions struct {
	Path         string
	Listen       string
	AuthorizeURL string
	TokenURL     string
	Out          io.Writer
	Timeout      time.Duration
}

type loginResult struct {
	auth *Auth
	err  error
}

// Login runs the PKCE callback listener only for the duration of this login.
func Login(ctx context.Context, opts LoginOptions) (*Auth, error) {
	opts = loginDefaults(opts)
	if err := authAbsent(opts.Path); err != nil {
		return nil, err
	}
	listener, err := listenLogin(opts.Listen)
	if err != nil {
		return nil, err
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	verifier, state := randomPKCE(), randomPKCE()
	redirect := "http://localhost:" + fmt.Sprint(listener.Addr().(*net.TCPAddr).Port) + "/auth/callback"
	authURL, err := authorizationURL(opts.AuthorizeURL, redirect, verifier, state)
	if err != nil {
		return nil, err
	}
	if _, err := fmt.Fprintln(opts.Out, authURL); err != nil {
		return nil, errors.New("write authorization URL failed")
	}
	result := make(chan loginResult, 1)
	var mutex sync.Mutex
	done := false
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/callback" {
			http.NotFound(w, r)
			return
		}
		mutex.Lock()
		defer mutex.Unlock()
		if done {
			http.Error(w, "login already completed", http.StatusGone)
			return
		}
		done = true
		auth, err := finishLogin(ctx, opts, r.URL.Query(), state, verifier, redirect)
		if err != nil {
			http.Error(w, "로그인 실패. 터미널을 확인하세요.", http.StatusBadRequest)
		} else {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintln(w, "로그인 완료, 이 창을 닫으세요")
		}
		if flush, ok := w.(http.Flusher); ok {
			flush.Flush()
		}
		result <- loginResult{auth, err}
		listener.Close()
	})}
	defer server.Close()
	err = server.Serve(listener)
	// Let the callback finish writing its HTTP response before closing connections.
	_ = server.Shutdown(ctx)
	select {
	case outcome := <-result:
		if errors.Is(outcome.err, context.DeadlineExceeded) {
			return nil, ErrLoginTimeout
		}
		return outcome.auth, outcome.err
	default:
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, ErrLoginTimeout
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("serve login callback: %w", err)
}

func loginDefaults(opts LoginOptions) LoginOptions {
	if opts.Listen == "" {
		opts.Listen = "127.0.0.1:1455"
	}
	if opts.AuthorizeURL == "" {
		opts.AuthorizeURL = defaultAuthorizeURL
	}
	if opts.TokenURL == "" {
		opts.TokenURL = defaultTokenURL
	}
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 5 * time.Minute
	}
	return opts
}

func authAbsent(path string) error {
	if _, err := os.Lstat(path); err == nil {
		return ErrAlreadyLoggedIn
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect authentication path: %w", err)
	}
	return nil
}

func listenLogin(address string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		return nil, errors.New("login listener must bind to 127.0.0.1")
	}
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		return nil, fmt.Errorf("login listener: %w", ErrPortInUse)
	}
	return listener, nil
}

func randomPKCE() string {
	data := make([]byte, 32)
	// crypto/rand.Read always fills the buffer or terminates the process.
	rand.Read(data)
	return base64.RawURLEncoding.EncodeToString(data)
}

func authorizationURL(endpoint, redirect, verifier, state string) (string, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return "", errors.New("invalid authorization endpoint")
	}
	digest := sha256.Sum256([]byte(verifier))
	parsed.RawQuery = url.Values{
		"response_type": {"code"}, "client_id": {oauthClientID}, "redirect_uri": {redirect},
		"scope":          {"openid profile email offline_access api.connectors.read api.connectors.invoke"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])}, "code_challenge_method": {"S256"},
		"state": {state}, "id_token_add_organizations": {"true"}, "codex_cli_simplified_flow": {"true"}, "originator": {"codex_cli_rs"},
	}.Encode()
	return parsed.String(), nil
}

func finishLogin(ctx context.Context, opts LoginOptions, query url.Values, state, verifier, redirect string) (*Auth, error) {
	if query.Get("state") != state {
		return nil, ErrStateMismatch
	}
	if code := query.Get("error"); code != "" {
		return nil, &ErrProviderDenied{Code: safeDenialCode(code)}
	}
	if query.Get("code") == "" {
		return nil, ErrAuthorizationCodeMissing
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {query.Get("code")}, "redirect_uri": {redirect}, "client_id": {oauthClientID}, "code_verifier": {verifier}}
	client := newHTTPClient(120 * time.Second)
	defer client.CloseIdleConnections()
	token, err := exchangeTokens(ctx, client, opts.TokenURL, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), nil, 0)
	if err != nil {
		return nil, err
	}
	if token.RefreshToken == "" {
		return nil, &ErrProviderRejected{Body: "token response has no refresh token"}
	}
	jwt := token.IDToken
	if jwt == "" {
		jwt = token.AccessToken
	}
	account, err := AccountIDFromJWT(jwt)
	if err != nil {
		return nil, err
	}
	auth := &Auth{Provider: "codex", AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, IDToken: token.IDToken, AccountID: account, ExpiresAt: time.Now().Add(time.Duration(token.ExpiresIn) * time.Second), path: opts.Path}
	if err := authAbsent(opts.Path); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := saveAuth(auth); err != nil {
		return nil, err
	}
	return auth, nil
}

func safeDenialCode(code string) string {
	switch code {
	case "access_denied", "invalid_request", "unauthorized_client", "unsupported_response_type", "invalid_scope", "server_error", "temporarily_unavailable":
		return code
	default:
		return "provider_error"
	}
}
