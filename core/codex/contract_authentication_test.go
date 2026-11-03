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
	"sync/atomic"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "theora-test-home-")
	if err != nil {
		panic(err)
	}
	for _, key := range []string{"HOME", "USERPROFILE"} {
		if err := os.Setenv(key, home); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		println(err.Error())
		code = 1
	}
	os.Exit(code)
}

func TestAuthentication(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"LoadAuthRequiresAccountIDOnlyForCodex", checkLoadAuthRequiresAccountIDOnlyForCodex},
		{"RegistryKeyHeaders", checkRegistryKeyHeaders},
		{"RegistryInvalidFiles", checkRegistryInvalidFiles},
		{"AuthKindCannotChange", checkAuthKindCannotChange},
		{"CheckAccess", checkAccess},
		{"KeyFiles", checkKeyFiles},
		{"HiveRequest", checkHiveRequest},
		{"CodexCredentialRequests", checkCodexCredentialRequests},
		{"RefreshRewritesFileAtomically", checkRefreshRewritesFileAtomically},
		{"RefreshSkipsSaveAfterLogout", checkRefreshSkipsSaveAfterLogout},
		{"RefreshAdoptsNewerLogin", checkRefreshAdoptsNewerLogin},
		{"ProviderRefreshRejectsInvalidResponse", checkProviderRefreshRejectsInvalidResponse},
		{"RefreshExchangesOnceAcrossOwners", checkRefreshExchangesOnceAcrossOwners},
		{"RefreshFailureReleasesLock", checkRefreshFailureReleasesLock},
		{"ClosedOwnerReleasesLock", checkClosedOwnerReleasesLock},
		{"TryFileLockErrors", checkTryFileLockErrors},
		{"WaitingRefreshHonorsContext", checkWaitingRefreshHonorsContext},
		{"UserAgentAndRefreshShareFileLock", checkUserAgentAndRefreshShareFileLock},
		{"WaitingUserAgentHonorsContext", checkWaitingUserAgentHonorsContext},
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

func checkKeyFiles(t *testing.T) {
	for _, tc := range []struct {
		provider, name, fields string
		invalid                bool
	}{
		{"codex", "key", `"api_key":"openai-test-secret-key-1234"`, false},
		{"codex", "mixed", `"api_key":"openai-test-secret-key-1234","access_token":"access"`, true},
		{"coral", "key", `"api_key":"cb-test-secret-key-1234"`, false},
		{"coral", "missing", `"access_token":"access","refresh_token":"refresh","expires_at":"2030-01-01T00:00:00Z"`, true},
		{"coral", "mixed", `"api_key":"cb-test-secret-key-1234","access_token":"access"`, true},
		{"coral", "workspace", `"api_key":"cb-test-secret-key-1234","workspace_id":"wrkspc_abc"`, true},
		{"hive", "key", `"api_key":"hive-test-secret-key-1234"`, false},
		{"hive", "missing", `"access_token":"access","refresh_token":"refresh","expires_at":"2030-01-01T00:00:00Z"`, true},
		{"hive", "mixed", `"api_key":"hive-test-secret-key-1234","access_token":"access"`, true},
		{"tokenharbor", "key", `"api_key":"th-test-secret-key-1234"`, false},
		{"tokenharbor", "missing", `"access_token":"access","refresh_token":"refresh","expires_at":"2030-01-01T00:00:00Z"`, true},
		{"tokenharbor", "mixed", `"api_key":"th-test-secret-key-1234","access_token":"access"`, true},
	} {
		t.Run(tc.provider+"/"+tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "auth.json")
			if err := os.WriteFile(path, []byte(`{"provider":"`+tc.provider+`",`+tc.fields+`}`), 0600); err != nil {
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
			if !auth.IsAPIKey() || auth.DisplayName(tc.provider) != "API 키 …1234" {
				t.Fatal("key identity lost")
			}
		})
	}
}

func checkHiveRequest(t *testing.T) {
	calls := 0
	auth := completionAuth()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/api/v3/chat/completions" || r.Header.Get("Authorization") != "Bearer "+auth.APIKey {
			t.Errorf("wrong Hive request: %s %s %v", r.Method, r.URL, r.Header)
		}
		for _, name := range []string{"ChatGPT-Account-ID", "OpenAI-Beta", "Originator", "session_id", "x-api-key", "anthropic-workspace-id"} {
			if len(r.Header.Values(name)) != 0 {
				t.Errorf("unexpected header %s", name)
			}
		}
		if r.Header.Get("User-Agent") == "codex_cli_rs" {
			t.Error("Codex user agent leaked")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["messages"] == nil {
			t.Errorf("not Chat Completions: %v %v", body, err)
		}
		fmt.Fprint(w, completionOKStream)
	}))
	defer server.Close()
	opts := HiveOptions()
	if opts.URL != "https://api-cdn.thehive.ai/api/v3/chat/completions" || opts.ModelsURL != "https://api-cdn.thehive.ai/api/v3/models" {
		t.Fatalf("wrong Hive endpoints: %+v", opts)
	}
	opts.URL = server.URL + "/api/v3/chat/completions"
	result, err := NewClient(auth, opts).Complete(context.Background(), Request{Model: "m"})
	if err != nil || result.Status != "completed" || len(result.Items) != 1 || result.Items[0].Text != "ok" || calls != 1 {
		t.Fatalf("response=%+v calls=%d err=%v", result, calls, err)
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
	entries := authEntries(t, filepath.Dir(a.path), filepath.Base(a.path))
	if len(entries) != 0 {
		t.Fatalf("unexpected auth artifacts: %v", entries)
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

// The owner that waited uses the file's tokens, including when the provider returns no new refresh token.
func checkRefreshExchangesOnceAcrossOwners(t *testing.T) {
	for _, rotated := range []bool{true, false} {
		t.Run(fmt.Sprint("rotated=", rotated), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "auth.json")
			if err := saveAuth(&Auth{Provider: "codex", AccessToken: "old-access", RefreshToken: "old-refresh", AccountID: "account-1", ExpiresAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), path: path}); err != nil {
				t.Fatal(err)
			}
			var exchanges atomic.Int32
			started, gate := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if exchanges.Add(1) == 1 {
					close(started)
					<-gate
				}
				reply := `{"access_token":"new-access","expires_in":3600}`
				if rotated {
					reply = `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`
				}
				fmt.Fprint(w, reply)
			}))
			defer server.Close()
			first, err := LoadAuth(path)
			if err != nil {
				t.Fatal(err)
			}
			second, err := LoadAuth(path)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := authTestContext(t)
			defer cancel()
			errs := make(chan error, 2)
			go func() { errs <- first.Refresh(ctx, NewClient(first, Options{TokenURL: server.URL})) }()
			<-started
			go func() { errs <- second.Refresh(ctx, NewClient(second, Options{TokenURL: server.URL})) }()
			close(gate)
			for range 2 {
				if err := <-errs; err != nil {
					t.Fatal(err)
				}
			}
			if got := exchanges.Load(); got != 1 {
				t.Fatalf("exchanged %d times for one shared file", got)
			}
			saved, err := LoadAuth(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, auth := range []*Auth{first, second} {
				if auth.AccessToken != "new-access" || auth.AccessToken != saved.AccessToken {
					t.Fatalf("owner uses %q, file has %q", auth.AccessToken, saved.AccessToken)
				}
			}
			wantRefresh := "old-refresh"
			if rotated {
				wantRefresh = "new-refresh"
			}
			if saved.RefreshToken != wantRefresh {
				t.Fatalf("refresh token %q", saved.RefreshToken)
			}
		})
	}
}

func checkRefreshFailureReleasesLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	if err := saveAuth(&Auth{Provider: "codex", AccessToken: "old-access", RefreshToken: "old-refresh", AccountID: "account-1", ExpiresAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), path: path}); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var exchanges atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if exchanges.Add(1) == 1 {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"refresh_token":"old-refresh"}`)
			return
		}
		fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
	}))
	defer server.Close()
	auth, err := LoadAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(auth, Options{TokenURL: server.URL})
	ctx, cancel := authTestContext(t)
	defer cancel()
	var rejected *ErrProviderRejected
	if err := auth.Refresh(ctx, client); !errors.As(err, &rejected) {
		t.Fatalf("want rejection, got %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(original) || auth.AccessToken != "old-access" {
		t.Fatal("failed exchange changed the credentials")
	}
	if err := auth.Refresh(ctx, client); err != nil {
		t.Fatalf("lock stayed held after a failed exchange: %v", err)
	}
	if saved, err := LoadAuth(path); err != nil || saved.AccessToken != "new-access" {
		t.Fatalf("saved %+v %v", saved, err)
	}
}

// Closing the handle releases the OS lock; the file stays as the shared lock target.
func checkClosedOwnerReleasesLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	if err := saveAuth(&Auth{Provider: "codex", AccessToken: "old-access", RefreshToken: "old-refresh", AccountID: "account-1", ExpiresAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), path: path}); err != nil {
		t.Fatal(err)
	}
	held, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	acquired, err := tryLockFile(held)
	if err != nil || !acquired {
		t.Fatalf("test owner could not hold the lock: %v %v", acquired, err)
	}
	release, acquired, err := TryLockFile(path + ".lock")
	if release != nil {
		defer release()
	}
	if err != nil || acquired {
		t.Fatalf("contended lock: acquired=%v err=%v", acquired, err)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	release, acquired, err = TryLockFile(path + ".lock")
	if err != nil || !acquired {
		t.Fatalf("released lock: acquired=%v err=%v", acquired, err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
	}))
	defer server.Close()
	auth, err := LoadAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := authTestContext(t)
	defer cancel()
	if err := auth.Refresh(ctx, NewClient(auth, Options{TokenURL: server.URL})); err != nil {
		t.Fatalf("lock left behind by an ended owner: %v", err)
	}
	if auth.AccessToken != "new-access" {
		t.Fatalf("access token %q", auth.AccessToken)
	}
}

func checkTryFileLockErrors(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(file, "binary.lock"), dir} {
		release, acquired, err := TryLockFile(path)
		if release != nil {
			defer release()
		}
		if err == nil || acquired || release != nil {
			t.Fatalf("invalid lock path %s: acquired=%v release=%v err=%v", path, acquired, release != nil, err)
		}
	}
}

// Never exchanges without the lock.
func checkWaitingRefreshHonorsContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	if err := saveAuth(&Auth{Provider: "codex", AccessToken: "old-access", RefreshToken: "old-refresh", AccountID: "account-1", ExpiresAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), path: path}); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	held, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	acquired, err := tryLockFile(held)
	if err != nil || !acquired {
		t.Fatalf("test owner could not hold the lock: %v %v", acquired, err)
	}
	var exchanges atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		fmt.Fprint(w, `{"access_token":"new-access","expires_in":3600}`)
	}))
	defer server.Close()
	auth, err := LoadAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := authTestContext(t)
	defer cancel()
	waiting := make(chan struct{}, 1)
	waitCtx, stop := context.WithCancel(ctx)
	defer stop()
	result := startAuthCall(t, waitCtx, func(ctx context.Context) error {
		return auth.Refresh(authLockContext{ctx, waiting}, NewClient(auth, Options{TokenURL: server.URL}))
	})
	awaitAuthStep(t, ctx, waiting, result)
	stop()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("want caller cancellation, got %v", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if got := exchanges.Load(); got != 0 {
		t.Fatalf("exchanged %d times without the lock", got)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil || string(data) != string(original) || auth.AccessToken != "old-access" {
		t.Fatal("waiting refresh changed the credentials")
	}
}

// Done is first consulted by LockFile's wait after an unsuccessful lock attempt.
type authLockContext struct {
	context.Context
	waiting chan struct{}
}

func (c authLockContext) Done() <-chan struct{} {
	select {
	case c.waiting <- struct{}{}:
	default:
	}
	return c.Context.Done()
}

func startAuthCall(t *testing.T, ctx context.Context, call func(context.Context) error) <-chan error {
	ctx, cancel := context.WithCancel(ctx)
	result := make(chan error, 1)
	go func() {
		result <- call(ctx)
		close(result)
	}()
	t.Cleanup(func() {
		cancel()
		for range result {
		}
	})
	return result
}

func checkUserAgentAndRefreshShareFileLock(t *testing.T) {
	for _, rotated := range []bool{true, false} {
		t.Run(fmt.Sprint("rotated=", rotated), func(t *testing.T) {
			ctx, cancel := authTestContext(t)
			defer cancel()
			path := filepath.Join(t.TempDir(), "auth.json")
			initial := &Auth{Provider: "claude", UserAgent: CLIUserAgent("claude", "2.1.1"), AccessToken: "old-access", RefreshToken: "old-refresh", ExpiresAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), path: path}
			if err := saveAuth(initial); err != nil {
				t.Fatal(err)
			}
			writer, err := LoadAuth(path)
			if err != nil {
				t.Fatal(err)
			}
			newUA, latestUA := CLIUserAgent("claude", "2.1.2"), CLIUserAgent("claude", "2.1.3")
			if err := writer.SetUserAgent(ctx, newUA); err != nil {
				t.Fatal(err)
			}
			entered, gate := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.UserAgent() != newUA {
					t.Errorf("refresh used stale UA %q, want %q", r.UserAgent(), newUA)
				}
				close(entered)
				select {
				case <-gate:
				case <-ctx.Done():
					return
				}
				reply := `{"access_token":"new-access","expires_in":3600}`
				if rotated {
					reply = `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`
				}
				fmt.Fprint(w, reply)
			}))
			t.Cleanup(server.Close)
			refreshed := startAuthCall(t, ctx, func(ctx context.Context) error {
				return initial.Refresh(ctx, NewClient(initial, Options{TokenURL: server.URL}))
			})
			awaitAuthStep(t, ctx, entered, refreshed)
			waiting := make(chan struct{}, 1)
			updated := startAuthCall(t, ctx, func(ctx context.Context) error {
				return writer.SetUserAgent(authLockContext{ctx, waiting}, latestUA)
			})
			awaitAuthStep(t, ctx, waiting, updated)
			close(gate)
			for _, result := range []<-chan error{refreshed, updated} {
				select {
				case err := <-result:
					if err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			current, err := LoadAuth(path)
			if err != nil {
				t.Fatal(err)
			}
			wantRefresh := "old-refresh"
			if rotated {
				wantRefresh = "new-refresh"
			}
			if current.AccessToken != "new-access" || current.RefreshToken != wantRefresh || current.UserAgent != latestUA || writer.AccessToken != current.AccessToken || writer.UserAgent != latestUA {
				t.Fatal("overlapping automatic writers lost tokens or the latest UA")
			}
		})
	}
}

func checkWaitingUserAgentHonorsContext(t *testing.T) {
	ctx, cancel := authTestContext(t)
	defer cancel()
	auth := &Auth{Provider: "claude", UserAgent: CLIUserAgent("claude", "2.1.1"), AccessToken: "old-access", RefreshToken: "old-refresh", ExpiresAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), path: filepath.Join(t.TempDir(), "auth.json")}
	if err := saveAuth(auth); err != nil {
		t.Fatal(err)
	}
	release, err := LockFile(ctx, auth.path+".lock")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	}()
	waiting := make(chan struct{}, 1)
	waitCtx, stop := context.WithCancel(ctx)
	defer stop()
	result := startAuthCall(t, waitCtx, func(ctx context.Context) error {
		return auth.SetUserAgent(authLockContext{ctx, waiting}, CLIUserAgent("claude", "2.1.2"))
	})
	awaitAuthStep(t, ctx, waiting, result)
	stop()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("want caller cancellation, got %v", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	current, err := LoadAuth(auth.path)
	if err != nil || current.UserAgent != auth.UserAgent || current.AccessToken != "old-access" || current.RefreshToken != "old-refresh" {
		t.Fatal("cancelled UA writer changed authentication")
	}
}

func assertAuthFiles(t *testing.T, path string) {
	entries := authEntries(t, filepath.Dir(path), filepath.Base(path))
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

// The refresh lock file stays on disk, so it is not a leftover.
func authEntries(t *testing.T, dir, base string) []os.DirEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	kept := make([]os.DirEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Name() != base+".lock" {
			kept = append(kept, entry)
		}
	}
	return kept
}

func checkRegistryKeyHeaders(t *testing.T) {
	original := Providers
	defer func() { Providers = original }()
	for _, header := range []string{"", "x-api-key"} {
		t.Run("header="+header, func(t *testing.T) {
			Providers = append(append([]Provider{}, original...), Provider{ID: "orca", Name: "Orca", Key: true, KeyOnly: true, KeyHeader: header})
			path := filepath.Join(t.TempDir(), "auth.json")
			if err := os.WriteFile(path, []byte("{\"provider\":\"orca\",\"api_key\":\"fixture-api-key-1234\"}"), 0600); err != nil {
				t.Fatal(err)
			}
			auth, err := LoadAuth(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := auth.Reload(); err != nil {
				t.Fatal(err)
			}
			if auth.DisplayName("orca") != "API 키 …1234" {
				t.Fatal("key display depends on provider name")
			}
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				bearer, key := "Bearer fixture-api-key-1234", ""
				if header != "" {
					bearer, key = "", "fixture-api-key-1234"
				}
				if r.Header.Get("Authorization") != bearer || r.Header.Get("x-api-key") != key || r.Header.Get("anthropic-workspace-id") != "" {
					t.Errorf("wrong headers: %v", r.Header)
				}
				if header != "" && len(r.Header.Values("Authorization")) != 0 {
					t.Error("Authorization must be absent")
				}
				if header == "" && len(r.Header.Values("x-api-key")) != 0 {
					t.Error("x-api-key must be absent")
				}
				if r.Method == "POST" {
					respondText(t, w)
				}
			}))
			defer server.Close()
			opts := Options{URL: server.URL, ModelsURL: server.URL, Headers: func(string) map[string]string { return nil }}
			client := NewClient(auth, opts)
			if err := client.CheckAccess(context.Background()); err != nil {
				t.Fatal(err)
			}
			if _, err := client.Complete(context.Background(), Request{}); err != nil {
				t.Fatal(err)
			}
			if calls != 2 {
				t.Fatal(calls)
			}
		})
	}
}

func checkRegistryInvalidFiles(t *testing.T) {
	for _, tc := range []struct{ name, provider, key string }{
		{"unknown", "orca", ""},
		{"xai key", "xai", "fixture-key"},
		{"key only oauth", "coral", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := &Auth{Provider: tc.provider, AccessToken: "test-access", path: filepath.Join(t.TempDir(), "auth.json")}
			fields := map[string]string{"provider": tc.provider, "api_key": tc.key, "access_token": "access", "refresh_token": "refresh", "expires_at": "2030-01-01T00:00:00Z", "account_id": "account"}
			if tc.key != "" {
				fields["access_token"] = ""
			}
			body, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(auth.path, body, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadAuth(auth.path); !errors.Is(err, ErrAuthFileInvalid) {
				t.Fatalf("LoadAuth: %v", err)
			}
			if err := auth.Reload(); !errors.Is(err, ErrAuthFileInvalid) {
				t.Fatalf("Reload: %v", err)
			}
			if auth.AccessToken != "test-access" {
				t.Fatal("invalid file changed live credentials")
			}
		})
	}
}

func checkAuthKindCannotChange(t *testing.T) {
	for _, tc := range []struct {
		name         string
		key, refresh bool
	}{
		{"OAuthToKeyReload", false, false},
		{"KeyToOAuthReload", true, false},
		{"OAuthToKeyRefresh", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "auth.json")
			oauth := &Auth{Provider: "claude", UserAgent: "claude-cli/2.1.3 (external, cli)", AccessToken: "test-access", RefreshToken: "test-refresh", ExpiresAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), path: path}
			key := &Auth{Provider: "claude", APIKey: "fixture-api-key-1234", path: path}
			first, next := oauth, key
			if tc.key {
				first, next = key, oauth
			}
			if err := saveAuth(first); err != nil {
				t.Fatal(err)
			}
			auth, err := LoadAuth(path)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := saveAuth(next); err != nil {
					t.Error(err)
				}
				fmt.Fprint(w, `{"access_token":"exchanged-access","refresh_token":"exchanged-refresh","expires_in":3600}`)
			}))
			defer server.Close()
			if tc.refresh {
				err = auth.Refresh(context.Background(), NewClient(auth, Options{TokenURL: server.URL}))
			} else {
				if err := saveAuth(next); err != nil {
					t.Fatal(err)
				}
				err = auth.Reload()
			}
			if !errors.Is(err, ErrAuthFileInvalid) {
				t.Fatalf("changed credential kind: %v", err)
			}
			if auth.AccessToken != first.AccessToken || auth.APIKey != first.APIKey || auth.RefreshToken != first.RefreshToken || auth.UserAgent != first.UserAgent || !auth.ExpiresAt.Equal(first.ExpiresAt) {
				t.Fatal("rejected kind change altered live credentials")
			}
			saved, err := LoadAuth(path)
			if err != nil || saved.AccessToken != next.AccessToken || saved.APIKey != next.APIKey {
				t.Fatalf("replacement file changed or invalid: %v", err)
			}
		})
	}
}

func checkAccess(t *testing.T) {
	for _, status := range []int{200, 201, 204, 400, 401, 302} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != "GET" || r.URL.Path != "/models" || r.Header.Get("Accept") != "application/json" {
					t.Errorf("wrong access request: %s %s", r.Method, r.URL)
				}
				w.Header().Set("Location", "/redirected")
				w.WriteHeader(status)
				fmt.Fprint(w, "{\"error\":{\"message\":\"test-access denied\"}}")
			}))
			defer server.Close()
			opts := Options{ModelsURL: server.URL + "/models", TokenURL: server.URL + "/token"}
			err := NewClient(testAuth(), opts).CheckAccess(context.Background())
			if status == 200 {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				var rejected *ErrProviderRejected
				if !errors.As(err, &rejected) || rejected.Status != status {
					t.Fatal(err)
				}
				if status == 204 {
					if rejected.Body != "" {
						t.Fatal(rejected.Body)
					}
				} else if rejected.Body != "{\"error\":{\"message\":\"[redacted] denied\"}}" {
					t.Fatal(rejected.Body)
				}
			}
			if calls != 1 {
				t.Fatalf("access check retried or redirected: %d", calls)
			}
		})
	}
	t.Run("bounded body", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(403)
			fmt.Fprint(w, strings.Repeat("x", 70<<10))
		}))
		defer server.Close()
		err := NewClient(testAuth(), Options{ModelsURL: server.URL}).CheckAccess(context.Background())
		var rejected *ErrProviderRejected
		if !errors.As(err, &rejected) || rejected.Status != 403 || len(rejected.Body) != 64<<10 {
			t.Fatalf("body cap not applied: %v", err)
		}
	})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Close()
	if err := NewClient(testAuth(), Options{ModelsURL: server.URL}).CheckAccess(context.Background()); !errors.Is(err, ErrProviderUnavailable) {
		t.Fatal(err)
	}
}
