package codex

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const claudeCLIFile = `{"claudeAiOauth":{"accessToken":"claude-access","refreshToken":"claude-refresh","expiresAt":1791288000123}}`
const xaiCLIFile = `{
	"a-older":{"key":"old-access","refresh_token":"old-refresh","create_time":"2026-10-01T12:00:00Z","expires_at":"2026-10-02T12:00:00Z"},
	"z-newer":{"key":"xai-access","refresh_token":"xai-refresh","create_time":"2026-10-06T12:00:00Z","expires_at":"2026-10-07T12:00:00Z"},
	"incomplete":{"key":"ignore-me","create_time":"2030-01-01T00:00:00Z"},
	"unrelated":"metadata"
}`

func testAdoptSuccess(t *testing.T) {
	t.Chdir(t.TempDir())
	home := t.TempDir()
	writeCLIFile(t, home, "claude", claudeCLIFile)
	writeCLIFile(t, home, "xai", xaiCLIFile)
	calls := 0
	version := func() (string, error) {
		calls++
		return "Claude Code 2.1.3 (build 9.9.9)\n", nil
	}
	for _, provider := range []string{"claude", "xai"} {
		auth, err := AdoptCLI(provider, home, filepath.Join(".theora", "config", provider+"-auth.json"), version)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(".theora", "config", provider+"-auth.json")
		saved, err := LoadAuth(path)
		if err != nil {
			t.Fatal(err)
		}
		checkAdoptedCredentials(t, provider, auth, saved)
		data := checkAdoptedFile(t, path, provider)
		if _, err := AdoptCLI(provider, home, path, version); !errors.Is(err, ErrAlreadyLoggedIn) {
			t.Fatalf("existing file not rejected: %v", err)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(data) {
			t.Fatal("existing auth was overwritten")
		}
	}
	if calls != 1 {
		t.Fatalf("version calls = %d, want 1", calls)
	}
	for provider, want := range map[string]string{"claude": claudeCLIFile, "xai": xaiCLIFile} {
		data, err := os.ReadFile(cliSourcePath(home, provider))
		if err != nil || string(data) != want {
			t.Fatal("CLI source was changed")
		}
	}
	entries, err := os.ReadDir(filepath.Join(".theora", "config"))
	if err != nil || len(entries) != 2 {
		t.Fatal("unexpected files after adoption")
	}
}

func checkAdoptedCredentials(t *testing.T, provider string, auth, saved *Auth) {
	if auth.Provider != provider || saved.Provider != provider || saved.AccountID != "" || saved.IDToken != "" {
		t.Fatal("incorrect adopted provider fields")
	}
	access, refresh, agent, expiry := "xai-access", "xai-refresh", "", time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	if provider == "claude" {
		access, refresh, agent, expiry = "claude-access", "claude-refresh", "claude-cli/2.1.3 (external, cli)", time.UnixMilli(1791288000123)
	}
	if saved.AccessToken != access || saved.RefreshToken != refresh || saved.UserAgent != agent || !saved.ExpiresAt.Equal(expiry) {
		t.Fatal("incorrect adopted credentials")
	}
	if auth.AccessToken != saved.AccessToken || !auth.ExpiresAt.Equal(saved.ExpiresAt) {
		t.Fatal("returned credentials differ from saved credentials")
	}
}

func checkAdoptedFile(t *testing.T, path, provider string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	wantFields := 4
	if provider == "claude" {
		wantFields++
	}
	if len(fields) != wantFields {
		t.Fatalf("incorrect saved fields: %v", fields)
	}
	stat, err := os.Stat(path)
	if err != nil || stat.Mode().Perm() != 0600 && stat.Mode().Perm() != 0666 {
		t.Fatalf("authentication permissions: %v, %v", stat, err)
	}
	return data
}

func testAdoptExpiryFallback(t *testing.T) {
	for _, expiry := range []string{`"bad"`, `null`, `123`} {
		t.Run(expiry, func(t *testing.T) {
			t.Chdir(t.TempDir())
			home := t.TempDir()
			writeCLIFile(t, home, "xai", `{"one":{"key":"access","refresh_token":"refresh","create_time":"2026-10-06T12:00:00Z","expires_at":`+expiry+`}}`)
			before := time.Now()
			auth, err := AdoptCLI("xai", home, filepath.Join(".theora", "config", "xai-auth.json"), nil)
			if err != nil {
				t.Fatal(err)
			}
			if auth.ExpiresAt.Before(before) || auth.ExpiresAt.After(time.Now()) {
				t.Fatal("invalid expiry did not default to now")
			}
			saved, err := LoadAuth(auth.path)
			if err != nil || !saved.ExpiresAt.Equal(auth.ExpiresAt) {
				t.Fatal("fallback expiry not persisted")
			}
			assertAuthFiles(t, auth.path)
		})
	}
}

func TestAdoptCLICredentials(t *testing.T) {
	t.Run("success", testAdoptSuccess)
	t.Run("invalid", testAdoptInvalidCredentials)
	t.Run("expiry_fallback", testAdoptExpiryFallback)
	t.Run("save_failure", func(t *testing.T) {
		t.Chdir(t.TempDir())
		home := t.TempDir()
		writeCLIFile(t, home, "xai", xaiCLIFile)
		if err := os.Mkdir(".theora", 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(".theora", "config"), []byte("not a directory"), 0600); err != nil {
			t.Fatal(err)
		}
		if auth, err := AdoptCLI("xai", home, filepath.Join(".theora", "config", "xai-auth.json"), nil); err == nil || auth != nil {
			t.Fatal("accepted unwritable auth destination")
		}
	})
}

func testAdoptInvalidCredentials(t *testing.T) {
	cases := []struct {
		name, provider, body, version string
		versionErr                    error
		want                          error
	}{
		{"claude_file_missing", "claude", "", "", nil, ErrClaudeCredentialsMissing},
		{"claude_object_missing", "claude", `{}`, "", nil, ErrClaudeCredentialsMissing},
		{"claude_access_missing", "claude", `{"claudeAiOauth":{"refreshToken":"secret","expiresAt":1791288000123}}`, "", nil, ErrClaudeCredentialsMissing},
		{"claude_refresh_missing", "claude", `{"claudeAiOauth":{"accessToken":"secret","expiresAt":1791288000123}}`, "", nil, ErrClaudeCredentialsMissing},
		{"claude_expiry_missing", "claude", `{"claudeAiOauth":{"accessToken":"secret","refreshToken":"secret"}}`, "", nil, ErrClaudeCredentialsMissing},
		{"claude_malformed", "claude", `{`, "", nil, ErrClaudeCredentialsMissing},
		{"version_failure", "claude", claudeCLIFile, "", errors.New("CLI failed"), ErrClaudeVersionUnknown},
		{"version_format", "claude", claudeCLIFile, "no version", nil, ErrClaudeVersionUnknown},
		{"xai_file_missing", "xai", "", "", nil, ErrXAICredentialsMissing},
		{"xai_entries_missing", "xai", `{}`, "", nil, ErrXAICredentialsMissing},
		{"xai_access_missing", "xai", `{"one":{"refresh_token":"secret"}}`, "", nil, ErrXAICredentialsMissing},
		{"xai_refresh_missing", "xai", `{"one":{"key":"secret"}}`, "", nil, ErrXAICredentialsMissing},
		{"xai_token_wrong_type", "xai", `{"one":{"key":123,"refresh_token":"secret"}}`, "", nil, ErrXAICredentialsMissing},
		{"xai_malformed", "xai", `{`, "", nil, ErrXAICredentialsMissing},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			home := t.TempDir()
			if tc.body != "" {
				writeCLIFile(t, home, tc.provider, tc.body)
			}
			version := func() (string, error) { return tc.version, tc.versionErr }
			auth, err := AdoptCLI(tc.provider, home, filepath.Join(t.TempDir(), "auth.json"), version)
			if !errors.Is(err, tc.want) || auth != nil {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if _, err := os.Stat(filepath.Join(".theora", "config", tc.provider+"-auth.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed adoption wrote auth file")
			}
		})
	}
	t.Run("nil_version", func(t *testing.T) {
		t.Chdir(t.TempDir())
		home := t.TempDir()
		writeCLIFile(t, home, "claude", claudeCLIFile)
		if _, err := AdoptCLI("claude", home, filepath.Join(t.TempDir(), "auth.json"), nil); !errors.Is(err, ErrClaudeVersionUnknown) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("unsupported_provider", func(t *testing.T) {
		t.Chdir(t.TempDir())
		if _, err := AdoptCLI("codex", t.TempDir(), filepath.Join(t.TempDir(), "auth.json"), nil); err == nil {
			t.Fatal("accepted codex CLI adoption")
		}
	})
}

func cliSourcePath(home, provider string) string {
	if provider == "claude" {
		return filepath.Join(home, ".claude", ".credentials.json")
	}
	return filepath.Join(home, ".grok", "auth.json")
}

func writeCLIFile(t *testing.T, home, provider, body string) {
	path := cliSourcePath(home, provider)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}
