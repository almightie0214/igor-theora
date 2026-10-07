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
