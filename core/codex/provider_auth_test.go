package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadAuthRequiresAccountIDOnlyForCodex(t *testing.T) {
	cases := []struct {
		provider, account, userAgent string
		invalid                      bool
	}{
		{"", "", "", true},
		{"", "account", "", false},
		{"codex", "", "", true},
		{"codex", "account", "", false},
		{"claude", "", "claude-cli/2.1.3 (external, cli)", false},
		{"claude", "account", "claude-cli/2.1.3 (external, cli)", false},
		{"claude", "", "", true},
		{"claude", "account", "", true},
		{"xai", "", "", false},
		{"xai", "account", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.provider+"/"+tc.account+"/"+tc.userAgent, func(t *testing.T) {
			fields := map[string]string{"access_token": "access", "refresh_token": "refresh", "expires_at": "2030-01-01T00:00:00Z"}
			if tc.provider != "" {
				fields["provider"] = tc.provider
			}
			if tc.account != "" {
				fields["account_id"] = tc.account
			}
			if tc.userAgent != "" {
				fields["user_agent"] = tc.userAgent
			}
			body, _ := json.Marshal(fields)
			path := filepath.Join(t.TempDir(), "auth.json")
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
			auth, err := LoadAuth(path)
			if tc.invalid {
				if !errors.Is(err, ErrAuthFileInvalid) || auth != nil {
					t.Fatalf("missing required field: auth=%v, err=%v", auth, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			wantProvider := tc.provider
			if wantProvider == "" {
				wantProvider = "codex"
			}
			if auth.Provider != wantProvider || auth.AccountID != tc.account || auth.UserAgent != tc.userAgent {
				t.Fatal("incorrect provider, account or user agent")
			}
		})
	}
}

type tokenEndpointCase struct {
	provider, endpoint, clientID, contentType string
}

func TestRefreshUsesProviderEndpoint(t *testing.T) {
	cases := []tokenEndpointCase{
		{"", "https://auth.openai.com/oauth/token", "app_EMoamEEZ73f0CkXaXp7hrann", "application/json"},
		{"codex", "https://auth.openai.com/oauth/token", "app_EMoamEEZ73f0CkXaXp7hrann", "application/json"},
		{"claude", "https://platform.claude.com/v1/oauth/token", "9d1c250a-e61b-44d9-88ed-5944d1962f5e", "application/json"},
		{"xai", "https://auth.x.ai/oauth2/token", "b1a00492-073a-47ea-816f-4c329264a828", "application/x-www-form-urlencoded"},
	}
	for _, tc := range cases {
		for _, override := range []bool{false, true} {
			for _, fallback := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/override=%t/fallback=%t", tc.provider, override, fallback), func(t *testing.T) {
					checkProviderRefresh(t, tc, override, fallback)
				})
			}
		}
	}
}

func checkProviderRefresh(t *testing.T, tc tokenEndpointCase, override, fallback bool) {
	now := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)
	auth := &Auth{Provider: tc.provider, UserAgent: "claude-cli/2.1.3 (external, cli)",
		AccessToken: "old-access", RefreshToken: "refresh+&= secret", AccountID: "account", ExpiresAt: now,
		path: filepath.Join(t.TempDir(), "auth.json")}
	if err := saveAuth(auth); err != nil {
		t.Fatal(err)
	}
	wantPath := "/oauth/token"
	if tc.provider == "claude" {
		wantPath = "/v1/oauth/token"
	}
	if tc.provider == "xai" {
		wantPath = "/oauth2/token"
	}
	if override {
		wantPath = "/custom/token"
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkTokenRequest(t, r, tc, wantPath, auth.UserAgent)
		if fallback {
			fmt.Fprint(w, `{"access_token":"new-access"}`)
		} else {
			fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"rotated","expires_in":7200}`)
		}
	}))
	defer server.Close()
	opts := Options{Now: func() time.Time { return now }}
	endpoint := tc.endpoint
	if override {
		opts.TokenURL = server.URL + wantPath
		endpoint = opts.TokenURL
	}
	client := NewClient(auth, opts)
	// Check the actual default destination, then route it to a real local server.
	local, _ := url.Parse(server.URL)
	client.http.Transport = tokenRouteTransport{t, endpoint, local, client.http.Transport}
	defer client.http.CloseIdleConnections()
	if err := auth.Refresh(context.Background(), client); err != nil {
		t.Fatal(err)
	}
	saved, err := LoadAuth(auth.path)
	if err != nil {
		t.Fatal(err)
	}
	refresh, seconds := "rotated", 7200
	if fallback {
		refresh, seconds = "refresh+&= secret", 3600
	}
	checkRefreshedCredentials(t, auth, saved, refresh, now.Add(time.Duration(seconds)*time.Second))
	assertAuthFiles(t, auth.path)
}

func checkRefreshedCredentials(t *testing.T, auth, saved *Auth, refresh string, expiry time.Time) {
	if saved.AccessToken != "new-access" || auth.AccessToken != saved.AccessToken || saved.RefreshToken != refresh || auth.RefreshToken != refresh ||
		!saved.ExpiresAt.Equal(expiry) || !auth.ExpiresAt.Equal(expiry) || saved.UserAgent != auth.UserAgent {
		t.Fatal("refreshed credentials or metadata not persisted")
	}
	provider := auth.Provider
	if provider == "" {
		provider = "codex"
	}
	if saved.Provider != provider {
		t.Fatal("provider not persisted")
	}
}

func checkTokenRequest(t *testing.T, r *http.Request, tc tokenEndpointCase, path, userAgent string) {
	if r.Method != "POST" || r.URL.Path != path || r.Header.Get("Content-Type") != tc.contentType {
		t.Errorf("incorrect token request: %s %s %s", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
	}
	if tc.provider == "claude" && r.Header.Get("User-Agent") != userAgent {
		t.Error("missing Claude User-Agent")
	}
	if tc.provider == "xai" && r.Header.Get("Accept") != "application/json" {
		t.Error("missing xAI Accept")
	}
	fields := tokenRequestFields(t, r, tc.provider)
	if len(fields) != 3 || fields["client_id"] != tc.clientID || fields["grant_type"] != "refresh_token" || fields["refresh_token"] != "refresh+&= secret" {
		t.Error("incorrect refresh fields")
	}
}

func tokenRequestFields(t *testing.T, r *http.Request, provider string) map[string]string {
	var fields map[string]string
	if provider == "xai" {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		fields = make(map[string]string)
		for key, values := range r.PostForm {
			if len(values) != 1 {
				t.Error("duplicate form field")
			}
			fields[key] = values[0]
		}
	} else if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
		t.Error(err)
	}
	return fields
}

type tokenRouteTransport struct {
	t        *testing.T
	endpoint string
	local    *url.URL
	base     http.RoundTripper
}

func (r tokenRouteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.String() != r.endpoint {
		r.t.Errorf("token endpoint = %s, want %s", req.URL, r.endpoint)
	}
	clone := req.Clone(req.Context())
	clone.URL.Scheme, clone.URL.Host = r.local.Scheme, r.local.Host
	clone.Host = r.local.Host
	return r.base.RoundTrip(clone)
}

func TestProviderRefreshRejectsInvalidResponse(t *testing.T) {
	for _, provider := range []string{"codex", "claude", "xai"} {
		for _, body := range []string{`{`, `{}`, `{"access_token":"new","expires_in":0}`, `{"access_token":"new","expires_in":9223372036854775807}`} {
			t.Run(provider+body, func(t *testing.T) {
				auth := &Auth{Provider: provider, UserAgent: "claude-cli/2.1.3 (external, cli)", AccessToken: "old", RefreshToken: "old-refresh", AccountID: "account", ExpiresAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), path: filepath.Join(t.TempDir(), "auth.json")}
				if err := saveAuth(auth); err != nil {
					t.Fatal(err)
				}
				original, err := os.ReadFile(auth.path)
				if err != nil {
					t.Fatal(err)
				}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
				defer server.Close()
				err = auth.Refresh(context.Background(), NewClient(auth, Options{TokenURL: server.URL}))
				var rejected *ErrProviderRejected
				if !errors.As(err, &rejected) {
					t.Fatalf("got %v", err)
				}
				data, err := os.ReadFile(auth.path)
				if err != nil || string(data) != string(original) || auth.AccessToken != "old" || auth.RefreshToken != "old-refresh" {
					t.Fatal("failed refresh changed credentials")
				}
				assertAuthFiles(t, auth.path)
			})
		}
	}
}
