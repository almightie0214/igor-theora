package codex

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRefreshSkipsSaveAfterLogout(t *testing.T) {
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

func TestRefreshAdoptsNewerLogin(t *testing.T) {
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

func TestSharedRefreshRetriesOnce(t *testing.T) {
	for _, query := range []bool{false, true} {
		t.Run(fmt.Sprint(query), func(t *testing.T) {
			a := quotaAuth(t, "codex")
			requests, tokens := make(chan struct{}, 8), make(chan struct{}, 8)
			release := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					tokens <- struct{}{}
					// A successful exchange need not change the access-token text.
					fmt.Fprint(w, `{"access_token":"test-access","expires_in":3600}`)
					return
				}
				requests <- struct{}{}
				<-release
				w.WriteHeader(401)
			}))
			defer srv.Close()
			c := NewClient(a, Options{URL: srv.URL, QuotaURL: srv.URL, TokenURL: srv.URL + "/token"})
			done := make(chan error, 2)
			for range 2 {
				go func() {
					var err error
					if query {
						_, err = c.Quota(context.Background())
					} else {
						_, err = c.Complete(context.Background(), Request{})
					}
					done <- err
				}()
			}
			// Both requests carry the same pre-exchange auth snapshot.
			<-requests
			<-requests
			close(release)
			for range 2 {
				var rejected *ErrProviderRejected
				if err := <-done; !errors.As(err, &rejected) {
					t.Fatalf("want second 401 rejection: %v", err)
				}
			}
			if len(tokens) != 1 || len(requests) != 2 {
				t.Fatalf("exchanges=%d retries=%d", len(tokens), len(requests))
			}
		})
	}
}

func TestAdoptCLIWritesGivenPath(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	writeCLIFile(t, home, "xai", xaiCLIFile)
	path := filepath.Join(t.TempDir(), "nested", "xai-auth.json")
	a, err := AdoptCLI("xai", home, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := LoadAuth(path)
	if err != nil || saved.AccessToken != a.AccessToken {
		t.Fatalf("%v", err)
	}
	after, err := os.Getwd()
	if err != nil || after != cwd {
		t.Fatal("adoption changed cwd")
	}
}
