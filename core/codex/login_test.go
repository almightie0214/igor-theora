package codex

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type loginOutput chan string

func (out loginOutput) Write(p []byte) (int, error) {
	out <- strings.TrimSpace(string(p))
	return len(p), nil
}

func startLogin(t *testing.T, opts LoginOptions) (<-chan string, <-chan loginResult) {
	out := make(loginOutput, 1)
	result := make(chan loginResult, 1)
	opts.Out = out
	if opts.Listen == "" {
		opts.Listen = "127.0.0.1:0"
	}
	if opts.Timeout == 0 {
		opts.Timeout = 9 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { auth, err := Login(ctx, opts); result <- loginResult{auth, err} }()
	return out, result
}

func TestLoginPKCEFlow(t *testing.T) {
	forms := make(chan url.Values, 1)
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Error("wrong token request format")
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		forms <- r.PostForm
		fmt.Fprintf(w, `{"access_token":"login-access","refresh_token":"login-refresh","id_token":%q,"expires_in":3600}`, authJWT("test-account"))
	}))
	defer tokenServer.Close()
	authorize := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callback, err := url.Parse(r.URL.Query().Get("redirect_uri"))
		if err != nil {
			t.Error(err)
			return
		}
		callback.RawQuery = url.Values{"state": {r.URL.Query().Get("state")}, "code": {"login-code"}}.Encode()
		http.Redirect(w, r, callback.String(), http.StatusFound)
	}))
	defer authorize.Close()
	path := filepath.Join(t.TempDir(), "config", "auth.json")
	out, result := startLogin(t, LoginOptions{Path: path, AuthorizeURL: authorize.URL, TokenURL: tokenServer.URL})
	printed := <-out
	authURL, err := url.Parse(printed)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Get(printed)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 || !strings.Contains(string(body), "로그인 완료") {
		t.Fatalf("callback response %d: %s", response.StatusCode, body)
	}
	got := <-result
	if got.err != nil {
		t.Fatal(got.err)
	}
	assertPKCEForm(t, authURL.Query(), <-forms)
	assertLoginFile(t, path, got.auth)
}

func assertPKCEForm(t *testing.T, query, form url.Values) {
	digest := sha256.Sum256([]byte(form.Get("code_verifier")))
	if query.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(digest[:]) {
		t.Fatal("PKCE challenge does not match verifier")
	}
	for _, field := range []string{"state", "code_verifier"} {
		value := query.Get(field)
		if field == "code_verifier" {
			value = form.Get(field)
		}
		raw, err := base64.RawURLEncoding.DecodeString(value)
		if err != nil || len(raw) != 32 {
			t.Fatalf("invalid %s", field)
		}
	}
	wantQuery := map[string]string{"response_type": "code", "client_id": oauthClientID, "scope": "openid profile email offline_access api.connectors.read api.connectors.invoke", "code_challenge_method": "S256", "id_token_add_organizations": "true", "codex_cli_simplified_flow": "true", "originator": "codex_cli_rs"}
	for key, value := range wantQuery {
		if query.Get(key) != value {
			t.Errorf("authorize %s = %q", key, query.Get(key))
		}
	}
	if len(form) != 5 || form.Get("grant_type") != "authorization_code" || form.Get("code") != "login-code" || form.Get("client_id") != oauthClientID || form.Get("redirect_uri") != query.Get("redirect_uri") {
		t.Fatalf("token form mismatch: %v", form)
	}
}

func assertLoginFile(t *testing.T, path string, auth *Auth) {
	saved, err := LoadAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.AccessToken != "login-access" || saved.AccountID != "test-account" || auth.AccountID != saved.AccountID {
		t.Fatal("login credentials missing")
	}
	if _, err := Login(context.Background(), LoginOptions{Path: path}); !errors.Is(err, ErrAlreadyLoggedIn) {
		t.Fatalf("existing login: %v", err)
	}
	if err := Logout(path); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAuth(path); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("logout: %v", err)
	}
}

func TestLoginRejectsStateMismatchAndProviderError(t *testing.T) {
	for _, mode := range []string{"state", "provider", "missing-code"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "auth.json")
			out, result := startLogin(t, LoginOptions{Path: path})
			authURL, err := url.Parse(<-out)
			if err != nil {
				t.Fatal(err)
			}
			query := authURL.Query()
			callback := query.Get("redirect_uri")
			values := url.Values{"state": {query.Get("state")}}
			if mode == "state" {
				values.Set("state", "wrong")
			}
			if mode == "provider" {
				values.Set("error", "access_denied")
			}
			response, err := http.Get(callback + "?" + values.Encode())
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			got := <-result
			switch mode {
			case "state":
				if !errors.Is(got.err, ErrStateMismatch) {
					t.Fatalf("got %v", got.err)
				}
			case "provider":
				var denied *ErrProviderDenied
				if !errors.As(got.err, &denied) || denied.Code != "access_denied" {
					t.Fatalf("got %v", got.err)
				}
			case "missing-code":
				if !errors.Is(got.err, ErrAuthorizationCodeMissing) {
					t.Fatalf("got %v", got.err)
				}
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed login wrote file")
			}
		})
	}
}

func TestLoginFailsWhenPortBusy(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, err = Login(context.Background(), LoginOptions{Path: filepath.Join(t.TempDir(), "auth.json"), Listen: listener.Addr().String(), Out: io.Discard})
	if !errors.Is(err, ErrPortInUse) {
		t.Fatalf("got %v", err)
	}
}

func TestLoginTimesOut(t *testing.T) {
	_, err := Login(context.Background(), LoginOptions{Path: filepath.Join(t.TempDir(), "auth.json"), Listen: "127.0.0.1:0", Out: io.Discard, Timeout: 10 * time.Millisecond})
	if !errors.Is(err, ErrLoginTimeout) {
		t.Fatalf("got %v", err)
	}
}

func TestLoginOnlyAcceptsLoopback(t *testing.T) {
	_, err := Login(context.Background(), LoginOptions{Path: filepath.Join(t.TempDir(), "auth.json"), Listen: "0.0.0.0:1455", Out: io.Discard})
	if err == nil {
		t.Fatal("public interface accepted")
	}
}

func TestLoginTokenErrorsAreRedacted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		fmt.Fprint(w, `{"message":"secret-code secret-access secret-refresh"}`)
	}))
	defer server.Close()
	out, result := startLogin(t, LoginOptions{Path: filepath.Join(t.TempDir(), "auth.json"), TokenURL: server.URL})
	authURL, err := url.Parse(<-out)
	if err != nil {
		t.Fatal(err)
	}
	callback := authURL.Query().Get("redirect_uri") + "?" + url.Values{"state": {authURL.Query().Get("state")}, "code": {"secret-code"}}.Encode()
	response, err := http.Get(callback)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	got := <-result
	if got.err == nil {
		t.Fatal("expected exchange failure")
	}
	for _, secret := range []string{"secret-code", "secret-access", "secret-refresh"} {
		if strings.Contains(got.err.Error(), secret) {
			t.Fatalf("secret in error: %v", got.err)
		}
	}
}

func TestLoginUsesAccessTokenWithoutIDToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"refresh","expires_in":3600}`, authJWT("fallback-account"))
	}))
	defer server.Close()
	opts := LoginOptions{Path: filepath.Join(t.TempDir(), "auth.json"), TokenURL: server.URL}
	query := url.Values{"state": {"state"}, "code": {"code"}}
	auth, err := finishLogin(context.Background(), opts, query, "state", "verifier", "http://localhost:1455/auth/callback")
	if err != nil {
		t.Fatal(err)
	}
	if auth.AccountID != "fallback-account" {
		t.Fatalf("account = %q", auth.AccountID)
	}
}

func TestLoginRejectsMissingAccount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"access_token":"access","refresh_token":"refresh","id_token":%q,"expires_in":3600}`, authJWT(""))
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "auth.json")
	opts := LoginOptions{Path: path, TokenURL: server.URL}
	query := url.Values{"state": {"state"}, "code": {"code"}}
	_, err := finishLogin(context.Background(), opts, query, "state", "verifier", "http://localhost:1455/auth/callback")
	if !errors.Is(err, ErrAccountIDMissing) {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing account wrote authentication")
	}
}
