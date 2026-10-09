package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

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
	if path == "/api/settings" {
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

func TestConsoleSettingsListsAccounts(t *testing.T) {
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

func TestConsoleQuotasPerAccount(t *testing.T) {
	t.Parallel()
	dir, s, _, h := writeConsole(t)
	consoleAccountFile(t, dir, "codex", "codex", "one@example.invalid", "one")
	consoleAccountFile(t, dir, "codex", "codex-2", "", "two")
	consoleAccountFile(t, dir, "xai", "xai-4", "", "")
	writeTestFile(t, filepath.Join(dir, ".theora", "config", "accounts.json"), `{"codex":["codex-2","codex"]}`)
	if err := writeAccountState(filepath.Join(dir, ".theora", "data", "accounts.state"), accountsState{Accounts: map[string]accountState{"codex-2": {State: "active"}, "codex": {State: "exhausted"}}}); err != nil {
		t.Fatal(err)
	}
	for key, plan := range map[string]string{"codex": "first-plan", "codex-2": "second-plan"} {
		if err := s.SaveQuota(context.Background(), key, store.Quota{Plan: plan, Windows: []store.QuotaWindow{{Label: "5h", UsedPercent: 42}}}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	rows := consoleRows(t, h, "/api/quotas")
	for i, want := range []consoleRow{
		{"provider": "codex", "key": "codex-2", "name": "two", "rank": float64(1), "state": "active", "plan": "second-plan"},
		{"provider": "codex", "key": "codex", "name": "one@example.invalid", "rank": float64(2), "state": "exhausted", "plan": "first-plan"},
		{"provider": "claude", "connected": false},
		{"provider": "xai", "key": "xai-4", "name": "xai-4", "rank": float64(1), "state": ""},
	} {
		if i >= len(rows) {
			t.Fatal(rows)
		}
		for key, value := range want {
			if rows[i][key] != value {
				t.Fatalf("row %d: %v want %v", i, rows[i], want)
			}
		}
	}
}

func TestConsoleProviderOrder(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	address, accepted := quotaListener(t)
	c.wake = address
	consoleAccountFile(t, dir, "codex", "codex", "", "one")
	consoleAccountFile(t, dir, "codex", "codex-2", "", "two")
	consoleAccountFile(t, dir, "claude", "claude", "", "three")
	path := filepath.Join(dir, ".theora", "config", "accounts.json")
	before := `{"codex":["codex","codex-2"],"claude":["claude"]}`
	writeTestFile(t, path, before)
	for _, body := range []string{
		`{"provider":"codex","accounts":["codex"]}`,
		`{"provider":"codex","accounts":["codex","codex"]}`,
		`{"provider":"codex","accounts":["codex","claude"]}`,
		`{"provider":"codex","accounts":["codex","codex-99"]}`,
		`{"provider":"unknown","accounts":[]}`,
		`{"provider":"codex","accounts":null}`,
		`{"provider":"codex","accounts":["codex","codex-2"],"extra":true}`,
	} {
		if r := consolePost(h, "/provider/order", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != before {
			t.Fatal("invalid input changed file", string(after), err)
		}
	}
	select {
	case <-accepted:
		t.Fatal("invalid order sent wake")
	default:
	}
	if r := consolePost(h, "/provider/order", `{"provider":"codex","accounts":["codex-2","codex"]}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	awaitSignal(t, accepted)
	doc, err := loadOrderDoc(filepath.Dir(path))
	if err != nil || !reflect.DeepEqual(doc, accountOrderDoc{"codex": {"codex-2", "codex"}, "claude": {"claude"}}) {
		t.Fatal(doc, err)
	}
	info, err := os.Stat(path)
	// Windows reports 0666 for writable files; Unix must report owner-only mode.
	if err != nil || (info.Mode().Perm() != 0600 && info.Mode().Perm() != 0666) {
		t.Fatal(info, err)
	}
}

func TestConsoleAccountWriteFailure(t *testing.T) {
	t.Parallel()
	dir, _, _, h := writeConsole(t)
	path := consoleAccountFile(t, dir, "codex", "codex", "", "one")
	before, _ := os.ReadFile(path)
	for _, endpoint := range []string{"/provider/connect", "/provider/disconnect", "/provider/order"} {
		if r := consolePost(h, endpoint, `{"provider":"codex","unknown":true}`); r.Code != 400 {
			t.Fatal(endpoint, r.Code, r.Body)
		}
		req := httptest.NewRequest("GET", "http://localhost:1234"+endpoint, nil)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != 405 || out.Header().Get("Allow") != "POST" {
			t.Fatal(endpoint, out.Code, out.Header())
		}
	}
	// A directory at the order document path causes a real read error, not a
	// malformed-document fallback, and must not change any account credentials.
	if err := os.Mkdir(filepath.Join(filepath.Dir(path), "accounts.json"), 0700); err != nil {
		t.Fatal(err)
	}
	if r := consolePost(h, "/provider/order", `{"provider":"codex","accounts":["codex"]}`); r.Code != 500 {
		t.Fatal(r.Code, r.Body)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatal("failed order changed auth", err)
	}
}

func TestConsoleProviderDisconnectAccount(t *testing.T) {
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

func TestConsoleProviderConnectAddsAccount(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	first := consoleAccountFile(t, dir, "codex", "codex", "first@example.invalid", "one")
	before, _ := os.ReadFile(first)
	at := time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return at }
	c.wake, _ = quotaListener(t)
	for i, identity := range []string{"two", "one"} {
		release := make(chan struct{})
		ch, take, remove := c.signals.subscribe()
		<-ch
		take()
		c.loginRun = func(ctx context.Context, provider, project string, out io.Writer) error {
			return addAccount(ctx, provider, project, func(_ context.Context, temp string) error {
				_, _ = io.WriteString(out, "https://example.invalid/authorize\n")
				<-release
				writeTestFile(t, temp, `{"provider":"codex","account_id":"`+identity+`","access_token":"fake-new-access","refresh_token":"fake-new-refresh","expires_at":"2027-01-01T00:00:00Z"}`)
				return nil
			})
		}
		if r := consolePost(h, "/provider/connect", `{"provider":"codex"}`); r.Code != 200 || !strings.Contains(r.Body.String(), "authorize") {
			t.Fatal(r.Code, r.Body)
		}
		awaitSignal(t, ch)
		take() // Successful POST, before asynchronous completion.
		if r := consolePost(h, "/provider/connect", `{"provider":"codex"}`); r.Code != 409 {
			t.Fatal(r.Code, r.Body)
		}
		close(release)
		awaitSignal(t, ch)
		if take()&1 == 0 {
			t.Fatal("no changed event")
		}
		remove()
		checkConsoleLoginResult(t, h, i == 1, at)
	}
	after, _ := os.ReadFile(first)
	if string(after) != string(before) {
		t.Fatal("first account changed")
	}
	keys := readAccountOrder(filepath.Dir(first), "codex", nil)
	if !reflect.DeepEqual(keys, []string{"codex", "codex-2"}) {
		t.Fatal(keys)
	}
	temps, _ := filepath.Glob(filepath.Join(filepath.Dir(first), "login-*.tmp"))
	if len(temps) != 0 {
		t.Fatal("temporary login files remain", temps)
	}
}

func checkConsoleLoginResult(t *testing.T, h http.Handler, duplicate bool, at time.Time) {
	req := httptest.NewRequest("GET", "http://localhost:1234/api/settings", nil)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	var settings struct {
		Accounts   []consoleRow
		LoginError *consoleLoginError `json:"login_error"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if out.Code != 200 || len(settings.Accounts) != 2 {
		t.Fatal(out.Code, out.Body)
	}
	if settings.Accounts[1]["key"] != "codex-2" {
		t.Fatal(settings)
	}
	if !duplicate {
		if settings.LoginError != nil {
			t.Fatal(settings.LoginError)
		}
		return
	}
	if settings.LoginError == nil {
		t.Fatal("duplicate failure not reported")
	}
	if settings.LoginError.Provider != "codex" || settings.LoginError.Message != "account_already_registered: first@example.invalid" || !settings.LoginError.At.Equal(at) {
		t.Fatal(settings.LoginError)
	}
}

func TestConsoleAccountReadOnly(t *testing.T) {
	t.Parallel()
	dir, s, c, h := writeConsole(t)
	path := consoleAccountFile(t, dir, "codex", "codex", "", "one")
	before, _ := os.ReadFile(path)
	calls := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.URL.Path
		http.Error(w, "unexpected request", 500)
	}))
	defer server.Close()
	auth, err := codex.LoadAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	opts := codex.CodexOptions(auth)
	opts.CatalogURL = server.URL + "/catalog"
	opts.QuotaURL = server.URL + "/quota"
	opts.TokenURL = server.URL + "/refresh"
	modelCalls := 0
	c.models = func(ctx context.Context, project, provider string) (consoleModelList, error) {
		modelCalls++
		if provider != "codex" {
			return consoleModelList{}, nil
		}
		return consoleModelNames(ctx, provider, auth, opts)
	}
	if err := s.SaveQuota(context.Background(), "codex", store.Quota{Plan: "cached"}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	rows := consoleRows(t, h, "/api/quotas")
	if modelCalls != 0 {
		t.Fatal("quota read queried provider", modelCalls)
	}
	if rows[0]["plan"] != "cached" {
		t.Fatal(rows)
	}
	rows = consoleRows(t, h, "/api/settings")
	if len(rows) != 1 || rows[0]["account_id"] != "one" {
		t.Fatal(rows)
	}
	select {
	case path := <-calls:
		t.Fatal("read caused network/refresh", path)
	default:
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("read changed credentials")
	}
	if _, err := os.Stat(runtimePath(dir, "quota")); !os.IsNotExist(err) {
		t.Fatal("read requested quota refresh", err)
	}
}
