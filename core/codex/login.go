package codex

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

var (
	ErrStateMismatch            = errors.New("OAuth state mismatch")
	ErrLoginTimeout             = errors.New("login timed out")
	ErrAuthorizationCodeMissing = errors.New("OAuth authorization code missing")
)

type ErrProviderDenied struct{ Code string }

func (e *ErrProviderDenied) Error() string {
	return "OAuth provider denied login: " + safeDenialCode(e.Code)
}

type LoginOptions struct {
	Config PKCEConfig
	Client *http.Client
	Show   func(url, code string) error
}

type loginResult struct {
	auth *Auth
	err  error
}

func Login(ctx context.Context, opts LoginOptions) (*Auth, error) {
	listener, err := listenLogin(opts.Config.Listen)
	if err != nil {
		return nil, err
	}
	defer listener.Close()
	// The callback port stays bound while a person signs in; release it if nobody does.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	verifier, state := randomPKCE(), randomPKCE()
	redirect := "http://localhost:" + fmt.Sprint(listener.Addr().(*net.TCPAddr).Port) + opts.Config.CallbackPath
	authURL, err := authorizationURL(opts, redirect, verifier, state)
	if err != nil {
		return nil, err
	}
	if err := opts.Show(authURL, ""); err != nil {
		return nil, errors.New("write authorization URL failed")
	}
	result := make(chan loginResult, 1)
	var mutex sync.Mutex
	done := false
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != opts.Config.CallbackPath {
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
			http.Error(w, lang.Text(lang.Current(), "로그인 실패. Theora로 돌아가 이유를 확인하세요."), http.StatusBadRequest)
		} else if opts.Config.SuccessURL != "" {
			http.Redirect(w, r, opts.Config.SuccessURL, http.StatusFound)
		} else {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintln(w, lang.Text(lang.Current(), "로그인 완료, 이 창을 닫으세요"))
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

func listenLogin(address string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		return nil, errors.New("login listener must bind to 127.0.0.1")
	}
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		return nil, fmt.Errorf("login listener: %s", lang.Text(lang.Current(), "1455 포트를 쓰는 프로세스를 종료하라"))
	}
	return listener, nil
}

func randomPKCE() string {
	data := make([]byte, 32)
	// crypto/rand.Read always fills the buffer or terminates the process.
	rand.Read(data)
	return base64.RawURLEncoding.EncodeToString(data)
}

func authorizationURL(opts LoginOptions, redirect, verifier, state string) (string, error) {
	parsed, err := url.Parse(opts.Config.AuthorizeURL)
	if err != nil {
		return "", errors.New("invalid authorization endpoint")
	}
	digest := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"response_type": {"code"}, "client_id": {opts.Config.ClientID}, "redirect_uri": {redirect},
		"scope": {opts.Config.Scope}, "code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])}, "code_challenge_method": {"S256"}, "state": {state},
	}
	for key, values := range opts.Config.Extra {
		query[key] = values
	}
	parsed.RawQuery = query.Encode()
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
	contentType, body := loginExchange(opts.Config, query.Get("code"), redirect, verifier, state)
	client := opts.Client
	if client == nil {
		client = NewHTTPClient(120 * time.Second)
		defer client.CloseIdleConnections()
	}
	var headers http.Header
	if opts.Config.Provider == "claude" {
		version, err := claudeVersion.load(ctx, client, false)
		if err != nil {
			return nil, err
		}
		headers = make(http.Header)
		headers.Set("User-Agent", claudeVersion.userAgent(version))
	}
	token, err := exchangeTokens(ctx, client, opts.Config.TokenURL, contentType, body, headers, 0)
	if err != nil {
		return nil, err
	}
	return loginAuth(opts, token)
}

func safeDenialCode(code string) string {
	switch code {
	case "access_denied", "invalid_request", "unauthorized_client", "unsupported_response_type", "invalid_scope", "server_error", "temporarily_unavailable":
		return code
	default:
		return "provider_error"
	}
}
