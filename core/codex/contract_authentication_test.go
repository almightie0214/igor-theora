package codex

import (
	"context"

	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuthentication(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"LoadAuthRequiresAccountIDOnlyForCodex", checkLoadAuthRequiresAccountIDOnlyForCodex},
		{"CoralKeyFiles", checkCoralKeyFiles},
		{"RefreshRewritesFileAtomically", checkRefreshRewritesFileAtomically},
		{"RefreshSkipsSaveAfterLogout", checkRefreshSkipsSaveAfterLogout},
		{"RefreshAdoptsNewerLogin", checkRefreshAdoptsNewerLogin},
		{"ProviderRefreshRejectsInvalidResponse", checkProviderRefreshRejectsInvalidResponse},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkLoadAuthRequiresAccountIDOnlyForCodex(t *testing.T) {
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

func checkCoralKeyFiles(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		invalid      bool
	}{
		{"key", `"api_key":"cb-test-secret-key-1234"`, false},
		{"missing", `"access_token":"access","refresh_token":"refresh","expires_at":"2030-01-01T00:00:00Z"`, true},
		{"mixed", `"api_key":"cb-test-secret-key-1234","access_token":"access"`, true},
		{"workspace", `"api_key":"cb-test-secret-key-1234","workspace_id":"wrkspc_abc"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "auth.json")
			if err := os.WriteFile(path, []byte(`{"provider":"coral",`+tc.fields+`}`), 0600); err != nil {
				t.Fatal(err)
			}
			auth, err := LoadAuth(path)
			if tc.invalid {
				if !errors.Is(err, ErrAuthFileInvalid) || auth != nil {
					t.Fatalf("auth=%v err=%v", auth, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !auth.IsAPIKey() || auth.DisplayName("coral") != "API 키 …1234" {
				t.Fatal("key identity lost")
			}
		})
	}
}

func checkRefreshRewritesFileAtomically(t *testing.T) {
	for _, fail := range []bool{true, false} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "auth.json")
			original := `{"access_token":"old-access","refresh_token":"old-refresh","id_token":"old-id","account_id":"account-1","email":"account@example.test","expires_at":"2020-01-01T00:00:00Z"}`
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			auth, err := LoadAuth(path)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("bad refresh request")
				}
				var request map[string]string
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if len(request) != 3 || request["grant_type"] != "refresh_token" || request["client_id"] != oauthClientID || request["refresh_token"] != "old-refresh" {
					t.Error("incorrect refresh token body")
				}
				if fail {
					w.WriteHeader(401)
					fmt.Fprint(w, `{"refresh_token":"old-refresh"}`)
					return
				}
				fmt.Fprintf(w, `{"access_token":"new-access","refresh_token":"new-refresh","id_token":%q,"expires_in":3600}`, authJWT("account-1"))
			}))
			defer server.Close()
			client := NewClient(auth, Options{TokenURL: server.URL})
			err = auth.Refresh(context.Background(), client)
			body, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if fail {
				var rejected *ErrProviderRejected
				if !errors.As(err, &rejected) {
					t.Fatalf("want rejection, got %v", err)
				}
				if string(body) != original || auth.AccessToken != "old-access" {
					t.Fatal("failed refresh changed credentials")
				}
				if strings.Contains(err.Error(), "old-refresh") {
					t.Fatal("refresh token leaked")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				saved, err := LoadAuth(path)
				if err != nil {
					t.Fatal(err)
				}
				if saved.AccessToken != "new-access" || saved.RefreshToken != "new-refresh" || saved.Email != "account@example.test" || saved.ExpiresAt.Before(time.Now()) {
					t.Fatal("credentials not replaced")
				}
			}
			assertAuthFiles(t, path)
		})
	}
}

func checkRefreshSkipsSaveAfterLogout(t *testing.T) {
	a := quotaAuth(t, "codex")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := Logout(a.path); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, `{"access_token":"exchanged-access","refresh_token":"exchanged-refresh","expires_in":3600}`)
	}))
	defer srv.Close()
	err := a.Refresh(context.Background(), NewClient(a, Options{TokenURL: srv.URL}))
	var rejected *ErrProviderRejected
	if !errors.Is(err, ErrNotLoggedIn) || !errors.As(err, &rejected) {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(a.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("logout undone: %v", err)
	}
	if a.AccessToken != "test-access" {
		t.Fatal("accepted discarded refresh")
	}
	entries, err := os.ReadDir(filepath.Dir(a.path))
	if err != nil || len(entries) != 0 {
		t.Fatalf("unexpected auth artifacts: %v %v", entries, err)
	}
}

func checkRefreshAdoptsNewerLogin(t *testing.T) {
	a := quotaAuth(t, "codex")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next := &Auth{Provider: "codex", AccessToken: "login-access", RefreshToken: "login-refresh", AccountID: "new-test-account", ExpiresAt: a.ExpiresAt, path: a.path}
		if err := saveAuth(next); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, `{"access_token":"exchanged-access","refresh_token":"exchanged-refresh","expires_in":3600}`)
	}))
	defer srv.Close()
	opts := CodexOptions(a)
	opts.TokenURL = srv.URL
	if err := a.Refresh(context.Background(), NewClient(a, opts)); err != nil {
		t.Fatal(err)
	}
	saved, err := LoadAuth(a.path)
	if err != nil || saved.AccessToken != "login-access" || a.AccessToken != saved.AccessToken || a.RefreshToken != "login-refresh" {
		t.Fatalf("%+v %v", saved, err)
	}
	if opts.Headers("")["ChatGPT-Account-ID"] != "new-test-account" {
		t.Fatal("cached account header")
	}
	assertAuthFiles(t, a.path)
}

func checkProviderRefreshRejectsInvalidResponse(t *testing.T) {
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

func assertAuthFiles(t *testing.T, path string) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatal("temporary file left behind")
	}
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := stat.Mode().Perm(); perm&0077 != 0 && perm != 0666 {
		t.Fatalf("permissions %o", perm)
	}
}
