package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseConsoleProviderDisconnectAccount(t *testing.T) {
	testHome(t)
	address, accepted := quotaListener(t)
	dir, _, _, h := writeConsoleWake(t, address)
	first := consoleAccountFile(t, dir, "codex", "codex", "", "one")
	second := consoleAccountFile(t, dir, "codex", "codex-2", "", "two")
	other := consoleAccountFile(t, dir, "claude", "claude", "", "three")
	path := secretsFileIn("accounts.json")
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
	testHome(t)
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
	writeTestFile(t, profilesPath(dir), `{"codex-2":{"plan":"Pro","until":"2027-02-02T00:00:00Z","at":"2026-11-05T00:00:00Z"}}`)
	consoleAccountFile(t, dir, "claude", "claude-3", "third@example.invalid", "third")
	writeTestFile(t, secretsFileIn("accounts.json"), `{"codex":["codex-9","codex-2"]}`)
	until := "2027-01-03T00:00:00Z"
	state := accountsState{Accounts: map[string]accountState{"codex-2": {State: "active"}, "codex": {State: "exhausted", Until: until, Reason: "limit"}, "claude-3": {State: "rejected", Reason: "denied"}}}
	if err := writeAccountState(filepath.Join(filepath.Dir(settingsDir()), "data", "accounts.state"), state); err != nil {
		t.Fatal(err)
	}
	rows := consoleRows(t, h, "/api/settings")
	if len(rows) != 3 {
		t.Fatal(rows)
	}
	for i, want := range []consoleRow{
		{"provider": "codex", "key": "codex-2", "rank": float64(1), "name": "second@example.invalid", "account_id": "second", "connected": true, "expires_at": "2020-01-01T00:00:00Z", "subscription_until": "2027-02-02T00:00:00Z", "plan": "Pro", "state": "active", "until": "", "reason": ""},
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

func caseHivePortalSessionTracked(t *testing.T) {
	testHome(t)
	_, _, _, h := writeConsole(t)
	for _, key := range []string{"hive", "hive-2"} {
		_, n, _ := accountNumberFromKey("hive", key)
		writeTestFile(t, filepath.Join(secretsDir(), accountFileName("hive", n, ".json")), `{"provider":"hive","api_key":"test-key-123456789012345"}`)
	}
	if err := writeConfigJSON(secretsDir(), "hive-auth.portal.json", consoleRow{"org_id": "77"}); err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, row := range consoleRows(t, h, "/api/settings") {
		keys[row["key"].(string)] = row["tracked"] == true
	}
	if !reflect.DeepEqual(keys, map[string]bool{"hive": true, "hive-2": false}) {
		t.Fatal("the session file decided the tracked rows wrong", keys)
	}
	if r := consolePost(h, "/provider/disconnect", `{"provider":"hive","account":"hive-auth.portal"}`); r.Code != 400 {
		t.Fatal("the session file name was accepted as an account", r.Code, r.Body)
	}
}

func caseClaudePortalSessionTracked(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) { checkKeyPortalTracked(t, provider) })
	}
}

func checkKeyPortalTracked(t *testing.T, provider string) {
	testHome(t)
	project, _, _, h := writeConsole(t)
	dir := secretsDir()
	for _, n := range []int{1, 2} {
		writeTestFile(t, filepath.Join(dir, accountFileName(provider, n, ".json")), fmt.Sprintf(`{"provider":%q,"api_key":"test-key-123456789012345"}`, provider))
	}
	consoleAccountFile(t, project, provider, provider+"-3", "", "subscription")
	for _, n := range []int{1, 3} {
		stem := strings.TrimSuffix(accountFileName(provider, n, ".json"), ".json")
		if err := writeConfigJSON(dir, stem+".portal.json", consoleRow{"org_id": "77"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"/api/settings", "/api/quotas"} {
		rows := map[string]consoleRow{}
		for _, row := range consoleRows(t, h, path) {
			rows[row["key"].(string)] = row
		}
		for _, tc := range []struct {
			key     string
			tracked bool
			portal  any
		}{
			{provider, true, true},
			{provider + "-2", false, false},
			{provider + "-3", true, nil},
		} {
			row := rows[tc.key]
			if row["tracked"] != tc.tracked || path == "/api/settings" && row["portal"] != tc.portal {
				t.Fatal(path, tc.key, "the session or auth kind was interpreted incorrectly", row)
			}
		}
	}
	if r := consolePost(h, "/provider/disconnect", fmt.Sprintf(`{"provider":%q,"account":%q}`, provider, provider+"-auth.portal")); r.Code != 400 {
		t.Fatal("the session file was accepted as an account", r.Code, r.Body)
	}
}

func consoleAccountFile(t *testing.T, dir, provider, key, email, id string) string {
	_, n, ok := accountNumberFromKey(provider, key)
	if !ok {
		t.Fatal(key)
	}
	path := secretsFileIn(accountFileName(provider, n, ".json"))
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

func caseProviderSnapshots(t *testing.T) {
	testHome(t)
	project, _, _, h := writeConsole(t)
	cliRoutePATH(t, false)
	shared := settingsDir()
	writeTestFile(t, filepath.Join(shared, "theora.json"), `{}`)
	writeTestFile(t, secretsFileIn("codex-auth.json"), `{"access_token":"shared-token","refresh_token":"shared-refresh","expires_at":"2099-01-01T00:00:00Z"}`)
	designOK(t, writeConfigJSON(secretsDir(), "agy-slot.json", agySlotState{Adding: true}))
	writeTestFile(t, projectConfigPath(project), sharedOwnSettings(t, shared))
	assertFileAbsent(t, filepath.Join(project, ".theora", "config", "codex-auth.json"))
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/snapshot", nil))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	var api map[string]any
	if err := json.Unmarshal(out.Body.Bytes(), &api); err != nil {
		t.Fatal(err)
	}
	base := nextScreen(t, openScreen(t, screenSignals(t.Context(), project), project, ""))
	if base.event != "base" {
		t.Fatal(base)
	}
	stream := base.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)
	want := make([]any, 0, len(codex.Providers)+2)
	for _, p := range codex.Providers {
		want = append(want, map[string]any{"id": p.ID, "name": p.Name, "login": p.Login, "key": p.Key, "connected": p.ID == "codex"})
	}
	want = append(want,
		map[string]any{"id": "agy", "name": "Antigravity CLI", "cli": true, "command": "agy", "connected": false, "accounts": codex.CLISlotSupported, "adding": codex.CLISlotSupported},
		map[string]any{"id": "claudecode", "name": "Claude Code CLI", "cli": true, "command": "claude", "connected": false},
	)
	for name, got := range map[string]any{"api": api["providers"], "events": stream["providers"]} {
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s providers = %#v want %#v", name, got, want)
		}
	}
}

func caseProviderKeys(t *testing.T) {
	testHome(t)
	for _, p := range codex.Providers {
		t.Run(p.ID, func(t *testing.T) {
			project, _, c, h := writeConsole(t)
			if !p.Login {
				r := consolePost(h, "/provider/connect", fmt.Sprintf(`{"provider":%q}`, p.ID))
				if r.Code != 400 || !strings.Contains(r.Body.String(), p.Name+"은 API 키로 연결한다") {
					t.Fatal(r.Code, r.Body)
				}
			}
			if !p.Key && p.ID != "codex" {
				if r := consolePost(h, "/provider/key", fmt.Sprintf(`{"provider":%q,"key":"test-key-123456789012345"}`, p.ID)); r.Code != 400 {
					t.Fatal(r.Code, r.Body)
				}
				return
			}
			checkRegisteredKey(t, project, c, h, p)
		})
	}
}

func checkRegisteredKey(t *testing.T, project string, c *consoleControl, h http.Handler, p codex.Provider) {
	if p.ServiceAccount {
		checkRegisteredServiceAccount(t, project, c, h)
		return
	}
	const key = "test-key-123456789012345"
	workspace := ""
	if p.ID == "claude" {
		workspace = "wrkspc_ABC123"
	}
	modelsPath := "/models?limit=100"
	if p.ID == "hive" {
		modelsPath = "/api/v3/models"
	} else if p.ID == "codex" {
		modelsPath = "/v1/models"
	}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "GET" || r.URL.RequestURI() != modelsPath || r.Header.Get("Accept") != "application/json" {
			t.Error("not the preset models GET", r.Method, r.URL, r.Header)
		}
		if p.KeyHeader == "" {
			if r.Header.Get("Authorization") != "Bearer "+key || r.Header.Get("x-api-key") != "" {
				t.Error("wrong Bearer headers", r.Header)
			}
		} else if r.Header.Get(p.KeyHeader) != key || r.Header.Get("Authorization") != "" {
			t.Error("wrong registered key header", r.Header)
		}
		if p.ID == "claude" && (r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("User-Agent") != "" || r.Header.Get("anthropic-workspace-id") != workspace) {
			t.Error("wrong Messages headers", r.Header)
		}
		fmt.Fprint(w, `{"error":{"message":"ignored on 200"}}`)
	}))
	defer srv.Close()
	c.providerPreset = func(name string, auth *codex.Auth) codex.Options {
		opts := providerOptions(name, auth)
		opts.ModelsURL = srv.URL + modelsPath
		return opts
	}
	extra := ""
	if workspace != "" {
		extra = fmt.Sprintf(`,"workspace_id":%q`, workspace)
	}
	r := consolePost(h, "/provider/key", fmt.Sprintf(`{"provider":%q,"key":%q%s}`, p.ID, key, extra))
	if r.Code != 200 || calls != 1 {
		t.Fatal(r.Code, r.Body, calls)
	}
	auth, err := codex.LoadAuth(authPath(p.ID))
	if err != nil || auth.APIKey != key || auth.WorkspaceID != workspace {
		t.Fatal("key not saved", err)
	}
	assertPrivateFile(t, authPath(p.ID))
	checkKeyAccountRows(t, h, p.ID, p.ID == "coral")
}

func consoleServiceJSON(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(map[string]string{"type": "service_account", "project_id": "project-one", "client_email": "one@example.test", "private_key_id": "key-one", "private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func checkRegisteredServiceAccount(t *testing.T, project string, c *consoleControl, h http.Handler) {
	if err := os.MkdirAll(secretsDir(), 0700); err != nil {
		t.Fatal(err)
	}
	raw := consoleServiceJSON(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			if r.ParseForm() != nil || r.Form.Get("assertion") == "" {
				t.Error("missing service assertion")
			}
			fmt.Fprint(w, `{"access_token":"service-token","expires_in":3600}`)
			return
		}
		if r.URL.Path != "/models" || r.Header.Get("Authorization") != "Bearer service-token" {
			t.Error("wrong service verification request")
		}
		fmt.Fprint(w, `{"publisherModels":[]}`)
	}))
	defer server.Close()
	c.providerPreset = func(name string, auth *codex.Auth) codex.Options {
		opts := providerOptions(name, auth)
		opts.TokenURL, opts.ModelsURL, opts.NoRefresh = server.URL+"/token", server.URL+"/models", true
		return opts
	}
	for _, invalid := range []string{`{`, strings.Replace(raw, `"service_account"`, `"other"`, 1), raw + strings.Repeat(" ", 16<<10)} {
		before := directorySnapshot(t, secretsDir())
		out := consolePost(h, "/provider/key", string(mustJSON(t, consoleRow{"provider": "vertex", "key": invalid})))
		if out.Code != 400 || !strings.Contains(out.Body.String(), "API 키 형식 오류") {
			t.Fatal("invalid service JSON accepted", out.Code, out.Body)
		}
		assertSnapshot(t, secretsDir(), before)
	}
	for i, key := range []string{raw, strings.ReplaceAll(raw, "\n", ""), strings.Replace(raw, "one@example.test", "two@example.test", 1), strings.Replace(raw, "key-one", "key-two", 1)} {
		before := directorySnapshot(t, secretsDir())
		out := consolePost(h, "/provider/key", string(mustJSON(t, consoleRow{"provider": "vertex", "key": key})))
		if out.Code != 200 {
			t.Fatal(out.Code, out.Body)
		}
		if i == 1 {
			assertSnapshot(t, secretsDir(), before)
		}
	}
	if got := accountFiles(secretsDir(), "vertex"); !reflect.DeepEqual(got, []string{"vertex", "vertex-2", "vertex-3"}) {
		t.Fatal("identity collision or duplicate allocated a number", got)
	}
	checkServiceAccountStored(t, project, h)
}

func checkServiceAccountStored(t *testing.T, project string, h http.Handler) {
	saved := readFileString(t, authPath("vertex"))
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(saved), &fields) != nil || fields["service_account"] == nil || fields["api_key"] != nil {
		t.Fatal("wrong persisted credential kind")
	}
	auth, err := codex.LoadAuth(authPath("vertex"))
	if err != nil || !auth.IsAPIKey() || auth.DisplayName("vertex") != "one@example.test" {
		t.Fatal("wrong service account identity", err)
	}
	checkKeyAccountRows(t, h, "vertex", false)
	row := consoleAccount(project, "vertex", "vertex", 1, accountState{})
	if row["name"] != "one@example.test" || row["kind"] != "api_key" {
		t.Fatal("service account is shown as subscription", row)
	}
	if _, err := subscriptionAccountPath(secretsDir(), "vertex", "vertex"); err == nil {
		t.Fatal("subscription route accepted service account")
	}
	if err := replaceLoggedInAccount(context.Background(), secretsDir(), "vertex", "vertex", "unused", auth); err == nil {
		t.Fatal("relogin accepted service account")
	}
	out := consolePost(h, "/provider/connect", `{"provider":"vertex","account":"vertex"}`)
	if out.Code != 400 {
		t.Fatal("service account relogin accepted", out.Code)
	}
}

func checkKeyAccountRows(t *testing.T, h http.Handler, provider string, tracked bool) {
	for _, path := range []string{"/api/settings", "/api/quotas"} {
		found := false
		for _, row := range consoleRows(t, h, path) {
			if row["key"] == provider {
				found = true
				if row["kind"] != "api_key" || row["tracked"] != tracked || path == "/api/settings" && row["plan"] != "" {
					t.Fatal(path, row)
				}
			}
		}
		if !found {
			t.Fatal("missing key account", path, provider)
		}
	}
}

func caseProviderKeyRejections(t *testing.T) {
	testHome(t)
	cases := []struct {
		name, provider string
		status, want   int
		message, shown string
	}{
		{"created is not access", "claude", 201, 502, "ignored", "HTTP 201"},
		{"empty success is not access", "claude", 204, 502, "", "HTTP 204"},
		{"workspace required", "claude", 400, 400, "anthropic-workspace-id is required", "워크스페이스 ID가 필요"},
		{"workspace missing", "claude", 404, 400, "Workspace missing", "워크스페이스를 찾을 수 없"},
		{"Codex server failure", "codex", 500, 502, "upstream failed", "Codex 키 확인 실패 (HTTP 500)"},
		{"Claude server failure", "claude", 500, 502, "upstream failed", "Claude 키 확인 실패 (HTTP 500)"},
		{"Coral server failure", "coral", 500, 502, "upstream failed", "Coral 키 확인 실패 (HTTP 500)"},
		{"Hive server failure", "hive", 500, 502, "upstream failed", "Hive 키 확인 실패 (HTTP 500)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, c, h := writeConsole(t)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(consoleRow{"error": consoleRow{"message": tc.message + " test-key-123456789012345"}})
			}))
			defer srv.Close()
			c.providerPreset = func(name string, auth *codex.Auth) codex.Options {
				opts := providerOptions(name, auth)
				opts.ModelsURL = srv.URL
				return opts
			}
			r := consolePost(h, "/provider/key", fmt.Sprintf(`{"provider":%q,"key":"test-key-123456789012345"}`, tc.provider))
			if r.Code != tc.want || !strings.Contains(r.Body.String(), tc.shown) || strings.Contains(r.Body.String(), "test-key-123456789012345") {
				t.Fatal(r.Code, r.Body)
			}
			assertFileAbsent(t, authPath(tc.provider))
		})
	}
}
