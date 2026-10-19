package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseConsoleProviderDisconnectAccount(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	address, accepted := quotaListener(t)
	c.wake = address
	first := consoleAccountFile(t, dir, "codex", "codex", "", "one")
	second := consoleAccountFile(t, dir, "codex", "codex-2", "", "two")
	other := consoleAccountFile(t, dir, "claude", "claude", "", "three")
	path := filepath.Join(dir, ".theora", "config", "accounts.json")
	writeTestFile(t, path, `{"codex":["codex-2","codex"],"claude":["claude"]}`)
	files := map[string][]byte{}
	for _, p := range []string{first, second, other, path} {
		files[p], _ = os.ReadFile(p)
	}
	for _, body := range []string{
		`{"provider":"codex"}`, `{"provider":"codex","account":""}`,
		`{"provider":"codex","account":"claude"}`, `{"provider":"codex","account":"codex-9"}`,
		`{"provider":"codex","account":"../codex"}`, `{"provider":"codex","account":"codex-02"}`,
		`{"provider":"bad","account":"codex"}`,
	} {
		if r := consolePost(h, "/provider/disconnect", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
		for p, before := range files {
			after, err := os.ReadFile(p)
			if err != nil || string(after) != string(before) {
				t.Fatal(p, err)
			}
		}
	}
	if r := consolePost(h, "/provider/disconnect", `{"provider":"codex","account":"codex-2"}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	awaitSignal(t, accepted)
	if _, err := os.Stat(second); !os.IsNotExist(err) {
		t.Fatal("account not deleted", err)
	}
	if _, err := os.Stat(strings.TrimSuffix(second, ".json") + ".used"); err != nil {
		t.Fatal("marker missing", err)
	}
	for _, p := range []string{first, other} {
		after, err := os.ReadFile(p)
		if err != nil || string(after) != string(files[p]) {
			t.Fatal("other auth changed", p, err)
		}
	}
	doc, err := loadOrderDoc(filepath.Dir(path))
	if err != nil || !reflect.DeepEqual(doc, accountOrderDoc{"codex": {"codex"}, "claude": {"claude"}}) {
		t.Fatal(doc, err)
	}
}

func caseConsoleSettingsListsAccounts(t *testing.T) {
	t.Parallel()
	dir, _, _, h := writeConsole(t)
	consoleAccountFile(t, dir, "codex", "codex", "", "first")
	path := consoleAccountFile(t, dir, "codex", "codex-2", "", "second")
	token := "fake." + base64.RawURLEncoding.EncodeToString([]byte(`{"email":"second@example.invalid","https://api.openai.com/auth":{"chatgpt_subscription_active_until":"2027-01-02T00:00:00Z"}}`)) + ".signature"
	raw, _ := os.ReadFile(path)
	var fields consoleRow
	_ = json.Unmarshal(raw, &fields)
	fields["id_token"] = token
	raw, _ = json.Marshal(fields)
	writeTestFile(t, path, string(raw))
	consoleAccountFile(t, dir, "claude", "claude-3", "third@example.invalid", "third")
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "accounts.json"), `{"codex":["codex-9","codex-2"]}`)
	until := "2027-01-03T00:00:00Z"
	state := accountsState{Accounts: map[string]accountState{"codex-2": {State: "active"}, "codex": {State: "exhausted", Until: until, Reason: "limit"}, "claude-3": {State: "rejected", Reason: "denied"}}}
	if err := writeAccountState(filepath.Join(dir, ".theora", "data", "accounts.state"), state); err != nil {
		t.Fatal(err)
	}
	rows := consoleRows(t, h, "/api/settings")
	if len(rows) != 3 {
		t.Fatal(rows)
	}
	for i, want := range []consoleRow{
		{"provider": "codex", "key": "codex-2", "rank": float64(1), "name": "second@example.invalid", "account_id": "second", "connected": true, "expires_at": "2020-01-01T00:00:00Z", "subscription_until": "2027-01-02T00:00:00Z", "state": "active", "until": "", "reason": ""},
		{"key": "codex", "rank": float64(2), "name": "first", "state": "exhausted", "until": until, "reason": "limit", "subscription_until": ""},
		{"provider": "claude", "key": "claude-3", "rank": float64(1), "name": "third@example.invalid", "state": "rejected", "reason": "denied", "subscription_until": ""},
	} {
		for key, value := range want {
			if rows[i][key] != value {
				t.Fatalf("row %d %s = %v want %v", i, key, rows[i][key], value)
			}
		}
	}
	data, _ := json.Marshal(rows)
	for _, secret := range []string{"fake-access", "fake-refresh", token, "access_token", "refresh_token", "id_token"} {
		if strings.Contains(string(data), secret) {
			t.Fatal("token exposed", secret)
		}
	}
}

func consoleAccountFile(t *testing.T, dir, provider, key, email, id string) string {
	_, n, ok := accountNumberFromKey(provider, key)
	if !ok {
		t.Fatal(key)
	}
	path := filepath.Join(dir, ".theora", "config", accountFileName(provider, n, ".json"))
	body, _ := json.Marshal(consoleRow{"provider": provider, "account_id": id, "email": email, "access_token": "fake-access", "refresh_token": "fake-refresh", "expires_at": "2020-01-01T00:00:00Z", "user_agent": "claude-cli/2.1.292 (external, cli)"})
	writeTestFile(t, path, string(body))
	return path
}

func consoleRows(t *testing.T, h http.Handler, path string) []consoleRow {
	req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	var rows []consoleRow
	if req.URL.Path == "/api/settings" {
		var value struct{ Accounts []consoleRow }
		if err := json.Unmarshal(out.Body.Bytes(), &value); err != nil {
			t.Fatal(err)
		}
		rows = value.Accounts
	} else if err := json.Unmarshal(out.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}
