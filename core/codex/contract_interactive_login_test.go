package codex

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestInteractiveLogin(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"LoginPKCEFlow", checkLoginPKCEFlow},
		{"LoginRejectsStateMismatchAndProviderError", checkLoginRejectsStateMismatchAndProviderError},
		{"LoginOnlyAcceptsLoopback", checkLoginOnlyAcceptsLoopback},
		{"XAIDeviceLoginFlow", checkXAIDeviceLoginFlow},
		{"XAIDeviceLoginDeniedAndExpired", checkXAIDeviceLoginDeniedAndExpired},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkLoginPKCEFlow(t *testing.T) {
	ctx, cancel := authTestContext(t)
	defer cancel()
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
	printed := awaitSignal(t, ctx, out, "login authorization URL")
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
	assertPKCEForm(t, authURL.Query(), awaitSignal(t, ctx, forms, "PKCE token form"))
	assertLoginFile(t, path, got.auth)
}

func checkLoginRejectsStateMismatchAndProviderError(t *testing.T) {
	for _, mode := range []string{"state", "provider", "missing-code"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "auth.json")
			out, result := startLogin(t, LoginOptions{Path: path})
			ctx, cancel := authTestContext(t)
			defer cancel()
			authURL, err := url.Parse(awaitSignal(t, ctx, out, "login authorization URL"))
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

func checkLoginOnlyAcceptsLoopback(t *testing.T) {
	_, err := Login(context.Background(), LoginOptions{Path: filepath.Join(t.TempDir(), "auth.json"), Listen: "0.0.0.0:1455", Out: io.Discard})
	if err == nil {
		t.Fatal("public interface accepted")
	}
}

func checkXAIDeviceLoginFlow(t *testing.T) {
	calls := 0
	jwt := "header." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"xai-account"}`)) + ".signature"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || r.Header.Get("Accept") != "application/json" {
			t.Error("wrong device request")
		}
		r.ParseForm()
		if r.Form.Get("client_id") != xaiClientID {
			t.Error("wrong client id")
		}
		if r.URL.Path == "/device" {
			if r.Form.Get("scope") != "openid profile email offline_access grok-cli:access api:access" {
				t.Error("wrong scope")
			}
			fmt.Fprint(w, `{"device_code":"device-secret","user_code":"ABCD-EFGH","verification_uri_complete":"https://example.invalid/device?user_code=ABCD-EFGH","expires_in":1800,"interval":1}`)
			return
		}
		if r.Form.Get("device_code") != "device-secret" || r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" {
			t.Error("wrong token form")
		}
		calls++
		switch calls {
		case 1, 2:
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"authorization_pending"}`)
		case 3:
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"slow_down"}`)
		default:
			fmt.Fprintf(w, `{"access_token":"access-secret","refresh_token":"refresh-secret","id_token":%q,"expires_in":21600}`, jwt)
		}
	}))
	defer server.Close()
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	start := now
	var waits []time.Duration
	shown := false
	opts := DeviceOptions{Path: filepath.Join(t.TempDir(), "auth.json"), DeviceURL: server.URL + "/device", TokenURL: server.URL + "/token",
		Now: func() time.Time { return now }, Wait: func(ctx context.Context, d time.Duration) error {
			waits = append(waits, d)
			now = now.Add(d)
			return ctx.Err()
		},
		Show: func(url, code string) error {
			shown = true
			if url != "https://example.invalid/device?user_code=ABCD-EFGH" || code != "ABCD-EFGH" {
				t.Error("wrong display")
			}
			return nil
		}}
	auth, err := LoginDevice(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !shown || calls != 4 || !reflect.DeepEqual(waits, []time.Duration{5 * time.Second, 5 * time.Second, 5 * time.Second, 10 * time.Second}) {
		t.Fatal("poll schedule", calls, waits)
	}
	saved, err := LoadAuth(opts.Path)
	if err != nil || auth.AccountID != "xai-account" || saved.AccountID != auth.AccountID || saved.IDToken != jwt || saved.Provider != "xai" || !saved.ExpiresAt.Equal(start.Add(21625*time.Second)) {
		t.Fatal("saved credentials", err)
	}
	if _, err := LoginDevice(context.Background(), opts); !errors.Is(err, ErrAlreadyLoggedIn) {
		t.Fatal(err)
	}
}

func checkXAIDeviceLoginDeniedAndExpired(t *testing.T) {
	for _, mode := range []string{"access_denied", "expired_token", "timeout", "cancel", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/device" {
					fmt.Fprint(w, `{"device_code":"secret-device","user_code":"USER","verification_uri_complete":"https://example.invalid","interval":5}`)
					return
				}
				w.WriteHeader(400)
				fmt.Fprintf(w, `{"error":%q,"error_description":"secret-access secret-refresh"}`, mode)
			}))
			defer srv.Close()
			now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
			path := filepath.Join(t.TempDir(), "auth.json")
			opts := DeviceOptions{Path: path, DeviceURL: srv.URL + "/device", TokenURL: srv.URL + "/token", Show: func(string, string) error { return nil }, Now: func() time.Time { return now },
				Wait: func(ctx context.Context, d time.Duration) error {
					if mode == "cancel" {
						return context.Canceled
					}
					if mode == "timeout" {
						now = now.Add(10 * time.Minute)
					} else {
						now = now.Add(d)
					}
					return nil
				}}
			_, err := LoginDevice(context.Background(), opts)
			want := map[string]error{"access_denied": ErrDeviceDenied, "expired_token": ErrDeviceExpired, "timeout": ErrLoginTimeout, "cancel": context.Canceled}[mode]
			if err == nil || (want != nil && !errors.Is(err, want)) {
				t.Fatal("wrong error", err)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatal("leaked token")
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed login wrote auth")
			}
		})
	}
}

func (out loginOutput) Write(p []byte) (int, error) {
	out <- strings.TrimSpace(string(p))
	return len(p), nil
}

type loginOutput chan string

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
