package codex

import (
	"context"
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

func TestLatestCLIVersion(t *testing.T) {
	for _, tag := range []string{"v2.1.300", "v2.1.3-beta", "2.1.3", "v2.1", "v2.1.3.4", "large", "exact", "http"} {
		t.Run(tag, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/repos/anthropics/claude-code/releases/latest" || r.Header.Get("Accept") != "application/vnd.github+json" || r.Header.Get("Authorization") != "" {
					t.Error("wrong GitHub request")
				}
				switch tag {
				case "http":
					w.WriteHeader(503)
				case "large", "exact":
					body := `{"tag_name":"v2.1.300"}`
					limit := 65536
					if tag == "large" {
						limit++
					}
					fmt.Fprint(w, body+strings.Repeat(" ", limit-len(body)))
				default:
					fmt.Fprintf(w, `{"tag_name":%q}`, tag)
				}
			}))
			defer srv.Close()
			got, err := LatestCLIVersion(context.Background(), "claude", srv.URL)
			if tag == "v2.1.300" || tag == "exact" {
				if err != nil || got != "2.1.300" {
					t.Fatal(got, err)
				}
			} else if err == nil {
				t.Fatal("invalid release accepted")
			}
		})
	}
	if _, err := LatestCLIVersion(context.Background(), "codex"); err == nil {
		t.Fatal("codex has no release row")
	}
	if CLIUserAgent("xai", "3.0.0") != "" {
		t.Fatal("xai has no release row")
	}
}

func TestSetUserAgentAfterLogout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	a := &Auth{Provider: "claude", UserAgent: CLIUserAgent("claude", "3.0.0"), AccessToken: "access", RefreshToken: "refresh", ExpiresAt: time.Now().Add(time.Hour), path: path}
	if err := saveAuth(a); err != nil {
		t.Fatal(err)
	}
	if err := Logout(path); err != nil {
		t.Fatal(err)
	}
	if err := a.SetUserAgent(CLIUserAgent("claude", "4.0.0")); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("logout recreated")
	}
}

func TestSetUserAgentHonorsFileChanges(t *testing.T) {
	for _, mode := range []string{"login", "lower", "higher"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "auth.json")
			a := &Auth{Provider: "claude", UserAgent: CLIUserAgent("claude", "3.0.0"), AccessToken: "access", RefreshToken: "refresh", ExpiresAt: time.Now().Add(time.Hour), path: path}
			if err := saveAuth(a); err != nil {
				t.Fatal(err)
			}
			if mode == "login" {
				next := &Auth{Provider: "claude", UserAgent: CLIUserAgent("claude", "3.1.0"), AccessToken: "new-access", RefreshToken: "new-refresh", ExpiresAt: a.ExpiresAt, path: path}
				if err := saveAuth(next); err != nil {
					t.Fatal(err)
				}
			}
			version := "4.0.0"
			if mode == "lower" {
				version = "2.1.292"
			}
			err := a.SetUserAgent(CLIUserAgent("claude", version))
			if err != nil {
				t.Fatal(err)
			}
			saved, err := LoadAuth(path)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"login": "3.1.0", "lower": "3.0.0", "higher": "4.0.0"}[mode]
			if saved.UserAgent != CLIUserAgent("claude", want) || a.CurrentUserAgent() != saved.UserAgent {
				t.Fatal("wrong UA")
			}
			if mode == "login" && (saved.AccessToken != "new-access" || a.RefreshToken != "new-refresh") {
				t.Fatal("new login overwritten")
			}
		})
	}
}
