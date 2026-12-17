package main_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 57: logging in to a provider lets that account request a model response.
func TestSRTAccountLogin(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := testdir.Home(t)
	writeSettings(t, home, allRoles(modelTarget("coral", "chat")))
	empty := childCLI(t, home, profile, "", "login", "coral")
	empty.Stdin = strings.NewReader(" \n")
	if out, err := empty.CombinedOutput(); err == nil || !strings.Contains(string(out), "API 키가 비어 있습니다") {
		t.Fatalf("empty key: %s, %v", out, err)
	}
	const key = "coral-fixture-login"
	login := childCLI(t, home, profile, "", "login", "coral")
	login.Stdin = strings.NewReader(key + "\n")
	if out, err := login.CombinedOutput(); err != nil {
		t.Fatalf("login: %v: %s", err, out)
	}
	const second = "coral-fixture-second"
	reply := func(account, text string) testdir.Answer {
		return func(r *http.Request, _ codex.Request) (codex.Response, error) {
			if r.Host != "inference.coralbricks.ai" || r.Header.Get("Authorization") != "Bearer "+account {
				t.Error("Coral request used the wrong host or account")
			}
			return testdir.Text(text), nil
		}
	}
	model := testdir.ModelServer(t, testdir.Steps(reply(key, "First account replied."), reply(second, "Second account replied.")))
	repo := projectRepo(t)
	c := startConsole(t, home, profile, model)
	events := c.events(t.Context(), "")
	path := c.createWithModel(repo, "Can I send messages?", "", modelTarget("coral", "chat"))
	c.waitReply(events, path, "First account replied.")
	checkConsoleRegistration(t, c, second)
	order := func(keys []string, status int) {
		c.call("PUT", "/api/accounts/order", map[string]any{"provider": "coral", "accounts": keys}, status)
	}
	order([]string{"coral-2", "coral"}, 200)
	for _, wrong := range [][]string{{"coral"}, {"coral-2", "coral-2"}, {"coral", "codex"}} {
		order(wrong, 400)
	}
	next := c.createWithModel(repo, "Which account starts this conversation?", "", modelTarget("coral", "chat"))
	c.waitReply(events, next, "Second account replied.")
	c.call("DELETE", "/api/accounts/coral-2", nil, 200)
	if _, err := os.Stat(filepath.Join(profile, ".theora", "secrets", "coral-auth-2.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed account credential: %v", err)
	}
}

func checkConsoleRegistration(t *testing.T, c *testConsole, second string) {
	t.Helper()
	body := map[string]string{"provider": "coral", "key": second}
	for _, invalid := range []map[string]string{
		{"provider": "unknown", "key": second}, {"provider": "xai", "key": second},
		{"provider": "coral", "key": " "}, {"provider": "vertex", "key": second},
		{"provider": "coral", second: "unknown field"}, {"provider": "coral", "key": strings.Repeat(second, 8192)},
	} {
		if bytes.Contains(c.call("POST", "/api/accounts", invalid, 400), []byte(second)) {
			t.Fatal("invalid registration returned the key")
		}
	}
	for range 2 {
		got := c.call("POST", "/api/accounts", body, 200)
		if bytes.Contains(got, []byte(second)) {
			t.Fatal("registration returned the key")
		}
	}
	var list struct {
		Accounts []struct{ Provider, Account, Kind string }
	}
	raw := c.call("GET", "/api/accounts", nil, 200)
	if json.Unmarshal(raw, &list) != nil || bytes.Contains(raw, []byte(second)) || len(list.Accounts) != 2 ||
		list.Accounts[1].Account != "coral-2" || list.Accounts[1].Kind != "key" {
		t.Fatal("registration did not list two key accounts")
	}
}

// Behavior 58: checking account status in a home with no Tasks leaves no empty work database.
func TestAccountStatusWithoutTaskDB(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	if out, err := childCLI(t, home, profile, "", "status").CombinedOutput(); err != nil {
		t.Fatalf("status: %v: %s", err, out)
	}
	err := filepath.WalkDir(home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err == nil && strings.HasPrefix(string(data), "SQLite format 3\x00") {
			return fmt.Errorf("status created a database at %s", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Behavior H3: a malformed order is reported alongside the numerically sorted accounts.
func TestAccountOrderError(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	dir := filepath.Join(profile, ".theora", "secrets")
	testdir.Write(t, filepath.Join(dir, "codex-auth-2.json"), `{"provider":"codex","api_key":"second"}`)
	broken := filepath.Join(dir, "codex-auth-3.json")
	testdir.Write(t, broken, `{"api_key":"synthetic-invalid-key"}`)
	path := filepath.Join(dir, "accounts.json")
	testdir.Write(t, path, "{\n !")
	c := startConsole(t, home, profile, "")
	var list struct {
		Accounts []struct {
			Account, Kind string
			LoggedIn      bool   `json:"logged_in"`
			AuthError     string `json:"auth_error"`
		}
		Error string `json:"order_error"`
	}
	c.get("/api/accounts", &list)
	if len(list.Accounts) < 3 || list.Accounts[0].Account != "codex" || list.Accounts[1].Account != "codex-2" || !strings.Contains(list.Error, path+":2:2:") {
		t.Fatalf("accounts: %+v", list)
	}
	row := list.Accounts[2]
	if row.Account != "codex-3" || row.LoggedIn || row.Kind != "" || !strings.Contains(row.AuthError, broken) || strings.Contains(row.AuthError, "synthetic-invalid-key") {
		t.Fatalf("unreadable account: %+v", row)
	}
	out, err := childCLI(t, home, profile, "", "status").CombinedOutput()
	if err != nil || !strings.Contains(string(out), broken) || !strings.Contains(string(out), list.Error) || !strings.Contains(string(out), "codex-2") {
		t.Fatalf("status: %v: %s", err, out)
	}
	checkBrokenAccounts(t, c, path, broken, list.Error)
}

func checkBrokenAccounts(t *testing.T, c *testConsole, path, broken, warning string) {
	t.Helper()
	for _, op := range []struct {
		method, path string
		body         any
	}{
		{"PUT", "/order", map[string]any{"provider": "codex", "accounts": []string{"codex", "codex-2", "codex-3"}}},
		{"PUT", "/codex/name", map[string]string{"provider": "codex", "name": "작업"}},
		{"POST", "", map[string]string{"provider": "codex", "key": "new-key"}},
		{"DELETE", "/codex-3", nil},
	} {
		var problem struct{ Error string }
		data := c.call(op.method, "/api/accounts"+op.path, op.body, 500)
		if json.Unmarshal(data, &problem) != nil || problem.Error != warning || !strings.Contains(problem.Error, "고치") || !strings.Contains(problem.Error, "지우") {
			t.Fatal(string(data))
		}
		if raw, err := os.ReadFile(path); err != nil || string(raw) != "{\n !" {
			t.Fatalf("order changed: %q %v", raw, err)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	c.call("DELETE", "/api/accounts/codex-3", nil, 200)
	if _, err := os.Stat(broken); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unreadable account was not removed: %v", err)
	}
}

// Behavior 59: refreshing quotas shows each account's remaining allowance and reports individual failures.
func TestAccountRefreshQuotas(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	secrets := filepath.Join(profile, ".theora", "secrets")
	for _, suffix := range []string{"", "-2"} {
		credential := accountOAuth("codex")
		credential["account_id"] = "member" + suffix
		credential["access_token"] = "token" + suffix
		testdir.WriteJSON(t, filepath.Join(secrets, "codex-auth"+suffix+".json"), credential)
	}
	var unavailable atomic.Bool
	handler := codexHandler(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/backend-api/codex/models" {
			fmt.Fprint(w, `{"models":[]}`)
			return
		}
		if r.URL.Path != "/backend-api/wham/usage" {
			http.NotFound(w, r)
			return
		}
		used, balance := 27, "19.50"
		switch r.Header.Get("Authorization") {
		case "Bearer token":
			if unavailable.Load() {
				http.Error(w, "quota unavailable", http.StatusForbidden)
				return
			}
		case "Bearer token-2":
			used, balance = 10, "30.00"
			if unavailable.Load() {
				used, balance = 40, "21.00"
			}
		default:
			http.Error(w, "unknown account", http.StatusForbidden)
			return
		}
		fmt.Fprintf(w, `{"rate_limit":{"primary_window":{"used_percent":%d,"limit_window_seconds":18000}},"credits":{"balance":%q}}`, used, balance)
	})
	started, release := make(chan struct{}, 1), make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	var requests atomic.Int32
	model := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "registry.npmjs.org" && requests.Add(1) == 2 {
			started <- struct{}{}
			select {
			case <-release:
			case <-time.After(10 * time.Second):
				t.Error("quota refresh waited for a new client version")
			}
		}
		handler(w, r)
	})
	c := startConsole(t, home, profile, model)
	refresh := func() map[string]string {
		t.Helper()
		var result struct{ Errors map[string]string }
		if err := json.Unmarshal(c.call("POST", "/api/accounts/refresh", nil, 200), &result); err != nil {
			t.Fatal(err)
		}
		return result.Errors
	}
	if failures := refresh(); len(failures) != 0 {
		t.Fatalf("refresh: %v", failures)
	}
	accountWantQuota(t, c, "codex", 73, "19.50")
	accountWantQuota(t, c, "codex-2", 90, "30.00")
	done := make(chan []byte, 1)
	go func() { done <- c.call("POST", usedModelsPath+"/refresh", nil, 200) }()
	receive(t, started, consoleEvents{activity: c.activity}, "version refresh")
	unavailable.Store(true)
	if failures := refresh(); len(failures) != 1 || failures["codex"] == "" {
		t.Fatalf("account errors: %v", failures)
	}
	accountWantQuota(t, c, "codex-2", 60, "21.00")
	finish()
	receive(t, done, consoleEvents{activity: c.activity}, "catalog refresh")
	if requests.Load() != 2 {
		t.Fatalf("registry requests: %d", requests.Load())
	}
}

func accountWantQuota(t *testing.T, c *testConsole, account string, remaining float64, credits string) {
	t.Helper()
	var list struct {
		Accounts []struct {
			Account, Credits string
			Windows          []struct {
				Remaining float64 `json:"remaining_percent"`
			}
		}
	}
	c.get("/api/accounts", &list)
	for _, a := range list.Accounts {
		if a.Account == account && a.Credits == credits {
			for _, w := range a.Windows {
				if w.Remaining == remaining {
					return
				}
			}
		}
	}
	t.Fatalf("expected %g%% and %s credits for %s, got %+v", remaining, credits, account, list.Accounts)
}

// Behavior 60: refreshing configured models shows available options and identifies a model that dropped its configured effort.
func TestAccountRefreshModels(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	// The catalog refresh deduplicates a target shared by the required roles.
	chat := []config.Target{modelTarget("codex", "chat")}
	roles := config.Roles{Orchestrator: chat, Implementer: chat, Reviewer: chat}
	roles.Reader = []config.Target{{Provider: "codex", Model: "second", Effort: "low"}}
	writeSettings(t, home, roles)
	testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), accountOAuth("codex"))
	var dropped, unavailable atomic.Bool
	var queries atomic.Int32
	model := codexServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/models" {
			http.NotFound(w, r)
			return
		}
		queries.Add(1)
		if unavailable.Load() {
			http.Error(w, "catalog is offline", 503)
			return
		}
		second := 200000
		efforts := `{"effort":"high"},{"effort":"low"}`
		if dropped.Load() {
			efforts = `{"effort":"high"}`
			second = 310000
		}
		fmt.Fprintf(w, `{"models":[{"slug":"second","context_window":%d,"supported_reasoning_levels":[{"effort":"low"}]},{"slug":"unconfigured","supported_reasoning_levels":[{"effort":"low"}]},{"slug":"chat","context_window":100000,"supported_reasoning_levels":[%s],"service_tiers":[{"id":"priority"}]}]}`, second, efforts)
	})
	models := func() (string, error) {
		out, err := childCLI(t, home, profile, model, "models", "codex").CombinedOutput()
		return string(out), err
	}
	out, err := models()
	if err != nil || !strings.Contains(out, "codex/chat") || !strings.Contains(out, "low") || !strings.Contains(out, "high") || !strings.Contains(out, "priority") {
		t.Fatalf("model options: %v: %s", err, out)
	}
	c := startConsole(t, home, profile, model)
	checkConsoleCatalog(t, c)
	checkUnknownWindow(t, c)
	unavailable.Store(true)
	checkManualModelFallback(t, c, models, "catalog is offline")
	unavailable.Store(false)
	dropped.Store(true)
	oldQueries := queries.Load()
	out, err = models()
	if err == nil || !strings.Contains(out, "codex/chat") || !strings.Contains(out, "지원하지") || !strings.Contains(out, "low") || !strings.Contains(out, "high") {
		t.Fatalf("unsupported effort: %v: %s", err, out)
	}
	if queries.Load() != oldQueries+1 || !strings.Contains(out, "codex/second 200000 → 310000") {
		t.Fatalf("CLI before-and-after per provider: %s", out)
	}
	checkCatalogLogout(t, c)
	checkManualModelFallback(t, c, models, "없는 계정")
	if got := string(c.call("GET", "/api/models", nil, 200)); strings.TrimSpace(got) != "[]" {
		t.Fatalf("CLI recreated a logged-out catalog: %s", got)
	}
}

// The provider may be offline while some or all configured targets have manual windows.
func checkManualModelFallback(t *testing.T, c *testConsole, models func() (string, error), reason string) {
	t.Helper()
	out, err := models()
	if err == nil || !strings.Contains(out, "codex/second ") || !strings.Contains(out, "→ 실패") || !strings.Contains(out, "→ 100000") || !strings.Contains(out, "목록 조회 실패") {
		t.Fatalf("mixed manual and provider windows: %v: %s", err, out)
	}
	var lists struct{ Roles config.Roles }
	c.get("/api/settings/roles", &lists)
	lists.Roles.Reader[0].ContextWindow = 210000
	c.call("PUT", "/api/settings/roles", lists, 200)
	out, err = models()
	if err != nil || strings.Count(out, reason) != 2 || strings.Count(out, "지정값 사용") != 2 || !strings.Contains(out, "→ 210000") {
		t.Fatalf("only manual windows: %v: %s", err, out)
	}
	lists.Roles.Reader[0].ContextWindow = 0
	c.call("PUT", "/api/settings/roles", lists, 200)
}

func checkUnknownWindow(t *testing.T, c *testConsole) {
	t.Helper()
	var lists struct{ Roles config.Roles }
	c.get("/api/settings/roles", &lists)
	type model struct {
		Model          string
		Window         *int `json:"context_window"`
		ProviderWindow *int `json:"provider_context_window"`
	}
	check := func(size int) {
		t.Helper()
		var catalog []model
		c.get("/api/models", &catalog)
		var used struct{ Models []model }
		c.get("/api/models/used", &used)
		i := slices.IndexFunc(catalog, func(m model) bool { return m.Model == "unconfigured" })
		if i < 0 || catalog[i].ProviderWindow != nil || (catalog[i].Window != nil) != (size > 0) || size > 0 && *catalog[i].Window != size {
			t.Fatalf("unknown provider window with override %d: %+v", size, catalog)
		}
		j := slices.IndexFunc(used.Models, func(m model) bool { return m.Model == "unconfigured" })
		if j < 0 || (used.Models[j].Window != nil) != (size > 0) {
			t.Fatalf("used models with override %d: %+v", size, used)
		}
	}
	check(0)
	tgt := modelTarget("codex", "unconfigured")
	lists.Roles.Reader = append(lists.Roles.Reader, tgt)
	c.call("PUT", "/api/settings/roles", lists, 200)
	check(tgt.ContextWindow)
	lists.Roles.Reader = lists.Roles.Reader[:len(lists.Roles.Reader)-1]
	c.call("PUT", "/api/settings/roles", lists, 200)
	check(0)
}

func checkCatalogLogout(t *testing.T, c *testConsole) {
	t.Helper()
	c.call("POST", "/api/accounts", map[string]string{"provider": "codex", "key": "extra-catalog-account"}, 200)
	for i, key := range []string{"codex", "codex-2"} {
		c.call("DELETE", "/api/accounts/"+key, nil, 200)
		var listed []json.RawMessage
		c.get("/api/models", &listed)
		if (len(listed) > 0) != (i == 0) {
			t.Fatalf("catalog after logout %s: %v", key, listed)
		}
	}
}

// Verify both the full list and the isolation of a failed refresh through the console.
func checkConsoleCatalog(t *testing.T, c *testConsole) {
	t.Helper()
	var listed []struct {
		Model  string
		Window int `json:"provider_context_window"`
	}
	c.get("/api/models", &listed)
	if len(listed) != 3 || listed[0].Model != "chat" || listed[0].Window != 100000 || listed[2].Model != "unconfigured" {
		t.Fatalf("full provider catalog: %+v", listed)
	}
	var refreshed struct {
		Models []map[string]any
		Error  string
	}
	if data := c.call("POST", "/api/models/refresh", map[string]string{"provider": "codex"}, 200); json.Unmarshal(data, &refreshed) != nil || refreshed.Error != "" || len(refreshed.Models) != 3 {
		t.Fatalf("catalog refresh: %s", data)
	}
	if data := c.call("POST", "/api/models/refresh", map[string]string{"provider": "coral"}, 200); json.Unmarshal(data, &refreshed) != nil || refreshed.Error == "" {
		t.Fatalf("provider without accounts: %s", data)
	}
	c.get("/api/models", &listed)
	if len(listed) != 3 {
		t.Fatalf("failed refresh replaced another catalog: %+v", listed)
	}
}

// Behavior 65: logging out an account clears its login status when the same home is queried again.
func TestAccountLogout(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	for _, suffix := range []string{"", "-2"} {
		account := accountOAuth("codex")
		account["email"] = map[string]string{"": "missing-domain", "-2": "reader@team@example.invalid"}[suffix]
		account["account_id"] = "reader" + suffix
		account["access_token"] = "credential" + suffix
		testdir.WriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth"+suffix+".json"), account)
	}
	checkAccountNames(t, home, profile)
	before, err := childCLI(t, home, profile, "", "status").CombinedOutput()
	if err != nil || !bytes.Contains(before, []byte("작업용 · ••••")) || bytes.Contains(before, []byte("missing-domain")) {
		t.Fatalf("masked email: %v: %s", err, before)
	}
	if out, err := childCLI(t, home, profile, "", "logout", "codex").CombinedOutput(); err != nil || !bytes.Contains(out, []byte("작업용 로그아웃함")) {
		t.Fatalf("logout: %v: %s", err, out)
	}
	out, err := childCLI(t, home, profile, "", "status").CombinedOutput()
	if err != nil || strings.Contains(string(out), "작업용") || strings.Contains(string(out), "@team") || !strings.Contains(string(out), "보조 · re••••@example.invalid") {
		t.Fatalf("status after logout: %v: %s", err, out)
	}
	doc, err := os.ReadFile(filepath.Join(profile, ".theora", "secrets", "accounts.json"))
	if err != nil || bytes.Contains(doc, []byte("작업용")) || !bytes.Contains(doc, []byte("보조")) {
		t.Fatalf("names after logout: %s %v", doc, err)
	}
}

// Names survive reordering and reopening the console without changing the credential keys.
func checkAccountNames(t *testing.T, home, profile string) {
	t.Helper()
	c := startConsole(t, home, profile, "")
	rename := func(key, name string, status int) string {
		t.Helper()
		return string(c.call("PUT", "/api/accounts/"+key+"/name", map[string]string{"provider": "codex", "name": name}, status))
	}
	rename("codex", "codex-2", 400)
	rename("codex-2", "codex", 400)
	rename("codex", "codex-3", 400)
	c.call("POST", "/api/accounts", map[string]string{"provider": "codex", "key": "another-fixture"}, 200)
	c.call("DELETE", "/api/accounts/codex-3", nil, 200)
	rename("codex", "작업용", 200)
	if got := rename("codex-2", " 작업용 ", 400); !strings.Contains(got, "이미") {
		t.Fatal(got)
	}
	rename("codex-2", "보조", 200)
	c.call("PUT", "/api/accounts/order", map[string]any{"provider": "codex", "accounts": []string{"codex-2", "codex"}}, 200)
	c.stop()
	c = startConsole(t, home, profile, "")
	var list struct {
		Accounts []struct{ Account, Name string }
	}
	c.get("/api/accounts", &list)
	if len(list.Accounts) < 2 || list.Accounts[0].Account != "codex-2" || list.Accounts[0].Name != "보조" || list.Accounts[1].Name != "작업용" {
		t.Fatal(list)
	}
	rename("codex-2", "", 200)
	if got := string(c.call("GET", "/api/accounts", nil, 200)); strings.Contains(got, "보조") {
		t.Fatal(got)
	}
	rename("codex-2", "보조", 200)
	c.stop()
}
