package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeKeyFile(t *testing.T, path, key string) {
	data, err := json.Marshal(map[string]string{"provider": "claude", "api_key": key})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeAPIKeyAuthFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	for _, provider := range []string{"", "codex", "xai", "other", "claude"} {
		for _, access := range []string{"", "access"} {
			data, err := json.Marshal(map[string]string{
				"provider": provider, "api_key": "abcdefghijklmnopqrstuvwx", "access_token": access,
				"refresh_token": "refresh", "expires_at": "2099-01-01T00:00:00Z",
				"account_id": "account", "user_agent": "claude-cli/test",
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			a, err := LoadAuth(path)
			valid := provider == "claude" && access == ""
			if valid && (err != nil || !a.IsAPIKey()) {
				t.Fatalf("key file: %v", err)
			}
			if !valid && !errors.Is(err, ErrAuthFileInvalid) {
				t.Fatalf("provider %q access %q: %v", provider, access, err)
			}
		}
	}
	assertKeyNameAndReload(t, path)
}

func assertKeyNameAndReload(t *testing.T, path string) {
	for _, tc := range []struct{ key, name string }{
		{"abcdefghijklmnopqrst", "API 키 …qrst"},
		{"abcdefghijklmnopqrs", "claude-2"},
	} {
		writeKeyFile(t, path, tc.key)
		a, err := LoadAuth(path)
		if err != nil || a.DisplayName("claude-2") != tc.name {
			t.Fatalf("display name: %v", err)
		}
		a.Email = "mail@example.test"
		if a.DisplayName("claude-2") != a.Email {
			t.Fatal("email should take precedence")
		}
		a.Email, a.AccountID = "", "account"
		if a.DisplayName("claude-2") != a.AccountID {
			t.Fatal("account ID should take precedence")
		}
		writeKeyFile(t, path, "changed-key-abcdefghijklmnop")
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}
		if a.APIKey != "changed-key-abcdefghijklmnop" || !a.IsAPIKey() {
			t.Fatal("Reload did not adopt key")
		}
	}
	if (&Auth{Provider: "claude"}).IsAPIKey() || (*Auth)(nil).IsAPIKey() {
		t.Fatal("non-key auth classified as key")
	}
}

func TestClaudeAPIKeyUserAgentNoWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	writeKeyFile(t, path, "test-key-abcdefghijklmnop")
	a, err := LoadAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetUserAgent("invalid UA ignored for keys"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) || a.CurrentUserAgent() != "" {
		t.Fatal("SetUserAgent changed key credentials", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := a.SetUserAgent("claude-cli/9.0.0 (external, cli)"); err != nil {
		t.Fatal("SetUserAgent tried to read a key file", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("SetUserAgent recreated key file", err)
	}
}

func TestClaudeAPIKeyScrubbed(t *testing.T) {
	key := "sk-ant-test-key_0123456789"
	for _, text := range []string{
		"error contains " + key,
		`api_key="unlisted-secret"`,
		`x-api-key: unlisted-secret`,
		`{"api_key":"unlisted-secret","message":"unlisted-secret"}`,
		`{"x-api-key":"unlisted-secret","message":"unlisted-secret"}`,
	} {
		got := safeBody([]byte(text))
		if strings.Contains(got, key) || strings.Contains(got, "unlisted-secret") {
			t.Fatalf("leaked secret: %s", got)
		}
	}
	value := map[string]any{"api_key": key, "x-api-key": "another-secret", "message": key + " another-secret"}
	data, err := json.Marshal(Redact(value))
	if err != nil || strings.Contains(string(data), key) || strings.Contains(string(data), "another-secret") {
		t.Fatal("Redact leaked a key", err)
	}
	for _, mode := range []string{"request", "query", "limit"} {
		t.Run(fmt.Sprint("changed-file-", mode), func(t *testing.T) { assertOldKeyScrubbed(t, mode) })
	}
}

func assertOldKeyScrubbed(t *testing.T, mode string) {
	const oldKey, nextKey = "old-unpatterned-secret-012345", "new-unpatterned-secret-678901"
	path := filepath.Join(t.TempDir(), "auth.json")
	writeKeyFile(t, path, oldKey)
	a, err := LoadAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("x-api-key") != oldKey {
			t.Error("request did not capture old key")
		}
		writeKeyFile(t, path, nextKey)
		if err := a.Reload(); err != nil {
			t.Error(err)
		}
		w.Header().Set("anthropic-ratelimit-note", oldKey+" "+nextKey)
		w.Header().Set("Retry-After", "0")
		if mode == "limit" {
			w.WriteHeader(429)
		} else {
			w.WriteHeader(400)
		}
		fmt.Fprint(w, "rejected "+oldKey+" "+nextKey)
	}))
	defer server.Close()
	var logs bytes.Buffer
	opts := Options{URL: server.URL, ModelsURL: server.URL, Headers: func(string) map[string]string { return nil }, Logger: slog.New(slog.NewJSONHandler(&logs, nil))}
	opts.Limit = func(http.Header, []byte) error { return &ErrCreditExhausted{Status: 429} }
	c := NewClient(a, opts)
	if mode == "query" {
		_, err = c.ModelWindows(context.Background())
	} else {
		_, err = c.Complete(context.Background(), Request{})
	}
	if err == nil || calls != 1 || a.APIKey != nextKey {
		t.Fatalf("calls %d, error %v", calls, err)
	}
	for _, secret := range []string{oldKey, nextKey} {
		if strings.Contains(err.Error(), secret) || strings.Contains(logs.String(), secret) {
			t.Fatal("in-flight request leaked a key after Reload")
		}
	}
	if mode == "limit" && !strings.Contains(logs.String(), "provider rate limit") {
		t.Fatal("rate limit log not exercised")
	}
}
