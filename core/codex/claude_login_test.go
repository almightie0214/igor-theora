package codex

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestClaudeLoginPKCEFlow(t *testing.T) {
	forms := make(chan map[string]string, 1)
	token := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("not a JSON POST")
		}
		var fields map[string]string
		if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
			t.Error(err)
		}
		forms <- fields
		fmt.Fprint(w, `{"access_token":"login-access","refresh_token":"login-refresh","expires_in":28800,"account":{"uuid":"test-account","email_address":"claude@example.test"}}`)
	}))
	defer token.Close()
	release := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"tag_name":"v2.2.0"}`) }))
	defer release.Close()
	authorize := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"state": {q.Get("state")}, "code": {"approved"}}.Encode(), http.StatusFound)
	}))
	defer authorize.Close()
	path := filepath.Join(t.TempDir(), "auth.json")
	opts := LoginOptions{Config: ClaudeLoginConfig(), Path: path, AuthorizeURL: authorize.URL, TokenURL: token.URL, ReleaseBaseURL: release.URL}
	out, result := startLogin(t, opts)
	printed := <-out
	parsed, err := url.Parse(printed)
	if err != nil {
		t.Fatal(err)
	}
	q := parsed.Query()
	assertClaudeQuery(t, q)
	browser := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Host == "platform.claude.com" {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	response, err := browser.Get(printed)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 302 || response.Header.Get("Location") != opts.Config.SuccessURL {
		t.Fatal("missing success redirect")
	}
	got := <-result
	if got.err != nil {
		t.Fatal(got.err)
	}
	assertClaudeExchange(t, q, <-forms)
	saved, err := LoadAuth(path)
	if err != nil || saved.Provider != "claude" || saved.AccountID != "test-account" || saved.Email != "claude@example.test" || saved.UserAgent != "claude-cli/2.2.0 (external, cli)" {
		t.Fatal("wrong saved login", err)
	}
	if _, err := Login(context.Background(), opts); !errors.Is(err, ErrAlreadyLoggedIn) {
		t.Fatal(err)
	}
}

func assertClaudeQuery(t *testing.T, q url.Values) {
	redirect, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || redirect.Hostname() != "localhost" || redirect.Port() == "0" || redirect.Port() == "" || redirect.Path != "/callback" {
		t.Fatal("wrong redirect", redirect, err)
	}
	want := map[string]string{"code": "true", "scope": "org:create_api_key user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload", "client_id": "9d1c250a-e61b-44d9-88ed-5944d1962f5e", "response_type": "code", "code_challenge_method": "S256"}
	for key, value := range want {
		if q.Get(key) != value {
			t.Errorf("authorize %s = %q", key, q.Get(key))
		}
	}
}

func assertClaudeExchange(t *testing.T, q url.Values, fields map[string]string) {
	digest := sha256.Sum256([]byte(fields["code_verifier"]))
	if len(fields) != 6 || q.Get("state") == "" || q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(digest[:]) {
		t.Fatal("invalid PKCE exchange")
	}
	raw, err := base64.RawURLEncoding.DecodeString(fields["code_verifier"])
	if err != nil || len(raw) != 32 {
		t.Fatal("invalid verifier")
	}
	want := map[string]string{"state": q.Get("state"), "redirect_uri": q.Get("redirect_uri"), "grant_type": "authorization_code", "code": "approved", "client_id": q.Get("client_id")}
	for key, value := range want {
		if fields[key] != value {
			t.Errorf("exchange %s mismatch", key)
		}
	}
}

func TestClaudeLoginStateMismatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	out, done := startLogin(t, LoginOptions{Config: ClaudeLoginConfig(), Path: path})
	parsed, _ := url.Parse(<-out)
	resp, err := http.Get(parsed.Query().Get("redirect_uri") + "?state=wrong&code=secret")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if result := <-done; !errors.Is(result.err, ErrStateMismatch) {
		t.Fatal(result.err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed login wrote file")
	}
}

func TestLoginUsesFloorWhenGitHubFails(t *testing.T) {
	for _, tag := range []string{"failure", "v2.0.1"} {
		t.Run(tag, func(t *testing.T) {
			release := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tag == "failure" {
					w.WriteHeader(503)
					return
				}
				fmt.Fprintf(w, `{"tag_name":%q}`, tag)
			}))
			defer release.Close()
			token := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh","expires_in":28800}`)
			}))
			defer token.Close()
			path := filepath.Join(t.TempDir(), "auth.json")
			opts := LoginOptions{Config: ClaudeLoginConfig(), Path: path, TokenURL: token.URL, ReleaseBaseURL: release.URL}
			a, err := finishLogin(context.Background(), opts, url.Values{"state": {"s"}, "code": {"c"}}, "s", "verifier", "http://localhost:1234/callback")
			if err != nil {
				t.Fatal(err)
			}
			if a.UserAgent != "claude-cli/2.1.292 (external, cli)" || a.AccountID != "" {
				t.Fatal("wrong floor/account")
			}
			saved, err := LoadAuth(path)
			if err != nil || saved.UserAgent != a.UserAgent {
				t.Fatal("UA not saved", err)
			}
		})
	}
}
