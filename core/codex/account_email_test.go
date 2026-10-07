package codex

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func emailJWT(email string) string {
	payload, _ := json.Marshal(map[string]string{"email": email})
	return "header." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}

func TestAccountEmailFields(t *testing.T) {
	cases := []struct{ provider, token, want string }{
		{"codex", emailJWT("codex@example.test"), "codex@example.test"},
		{"xai", emailJWT("xai@example.test"), "xai@example.test"},
		{"codex", emailJWT(""), ""},
		{"claude", "", "claude@example.test"},
	}
	for _, tc := range cases {
		path := filepath.Join(t.TempDir(), "auth.json")
		email := tc.want
		if tc.provider == "codex" || tc.provider == "xai" {
			email = ""
		}
		item := Auth{Provider: tc.provider, AccessToken: "access", RefreshToken: "refresh", IDToken: tc.token, AccountID: "id", Email: email, ExpiresAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), UserAgent: "claude-cli/2.1.3 (external, cli)", path: path}
		if err := saveAuth(&item); err != nil {
			t.Fatal(err)
		}
		loaded, err := LoadAuth(path)
		if err != nil || loaded.Email != tc.want {
			t.Fatalf("%s email = %q, %v", tc.provider, loaded.Email, err)
		}
	}
}

func TestAccountEmailReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	initial := Auth{Provider: "codex", AccessToken: "a", RefreshToken: "r", AccountID: "id", IDToken: emailJWT("before@test"), ExpiresAt: time.Now().Add(time.Hour), path: path}
	if err := saveAuth(&initial); err != nil {
		t.Fatal(err)
	}
	shared, err := LoadAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	if shared.Email != "before@test" {
		t.Fatalf("legacy email extraction: %q", shared.Email)
	}
	changed := `{"provider":"codex","access_token":"b","refresh_token":"s","account_id":"id2","id_token":"` + emailJWT("after@test") + `","email":"stored@test","expires_at":"2030-01-01T00:00:00Z"}`
	if err := os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if err := shared.Reload(); err != nil {
		t.Fatal(err)
	}
	if shared.Email != "stored@test" {
		t.Fatalf("Reload lost explicit email: %q", shared.Email)
	}
}

func TestAccountDisplayName(t *testing.T) {
	cases := []struct {
		auth *Auth
		key  string
		want string
	}{
		{&Auth{Email: "name@example.test", AccountID: "account"}, "codex-2", "name@example.test"},
		{&Auth{AccountID: "account"}, "claude-2", "account"},
		{&Auth{}, "claude-3", "claude-3"},
		{nil, "claude", "claude"},
	}
	for _, tc := range cases {
		if got := tc.auth.DisplayName(tc.key); got != tc.want {
			t.Errorf("DisplayName(%q) = %q, want %q", tc.key, got, tc.want)
		}
	}
}

func TestEmailFromJWTInput(t *testing.T) {
	if _, err := EmailFromJWT("bad-token"); err == nil {
		t.Fatal("accepted invalid token")
	}
	if got, err := EmailFromJWT(emailJWT("")); err != nil || got != "" {
		t.Fatalf("empty email = %q, %v", got, err)
	}
}
