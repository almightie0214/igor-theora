package main_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func accountTarget(provider, model string) config.Target {
	return config.Target{Provider: provider, Model: model, Effort: "low", ContextWindow: 100000}
}

func accountRoles(target config.Target) config.Roles {
	one := []config.Target{target}
	return config.Roles{Orchestrator: one, Implementer: one, Reviewer: one, Assistant: one}
}

func accountWriteJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	testdir.Write(t, path, string(data))
}

func accountSettings(t *testing.T, home string, roles config.Roles) {
	t.Helper()
	accountWriteJSON(t, filepath.Join(home, "config", "theora.json"), map[string]any{"roles": roles})
}

func accountServer(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

func accountText(text string) codex.Response {
	return testdir.TaskReply(codex.Item{Kind: "message", Role: "assistant", Text: text})
}

// Behavior 57: logging in to a provider lets that account request a model response.
func TestAccountLogin(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	accountSettings(t, home, accountRoles(accountTarget("coral", "chat")))
	const key = "coral-fixture-login"
	login := childCLI(t, home, profile, "", "login", "coral")
	login.Stdin = strings.NewReader(key + "\n")
	if out, err := login.CombinedOutput(); err != nil {
		t.Fatalf("login: %v: %s", err, out)
	}
	const answer = "Your account can send messages."
	model := testdir.ModelServer(t, func(r *http.Request, _ codex.Request) (codex.Response, error) {
		if r.Host != "inference.coralbricks.ai" || r.Header.Get("Authorization") != "Bearer "+key {
			return codex.Response{}, &testdir.HTTPError{Status: 401}
		}
		return accountText(answer), nil
	})
	repo := chatRepo(t)
	c := startConsole(t, home, profile, model)
	events := c.events(t.Context(), "")
	path := c.createConversation(repo, "Can I send messages?")
	accountWaitReply(t, c, events, path, answer)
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

// Behavior 59: refreshing quotas shows each account's remaining allowance and reports individual failures.
func TestAccountRefreshQuotas(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	secrets := filepath.Join(profile, ".theora", "secrets")
	for _, suffix := range []string{"", "-2"} {
		credential := accountOAuth("codex")
		credential["account_id"] = "member" + suffix
		credential["access_token"] = "token" + suffix
		accountWriteJSON(t, filepath.Join(secrets, "codex-auth"+suffix+".json"), credential)
	}
	var unavailable atomic.Bool
	model := accountServer(t, func(w http.ResponseWriter, r *http.Request) {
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
		fmt.Fprintf(w, `{"rate_limit":{"primary_window":{"used_percent":%d,"limit_window_seconds":18000}},"credits":{"has_credits":true,"balance":%q}}`, used, balance)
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
	unavailable.Store(true)
	if failures := refresh(); len(failures) != 1 || failures["codex"] == "" {
		t.Fatalf("account errors: %v", failures)
	}
	accountWantQuota(t, c, "codex-2", 60, "21.00")
}

func accountWantQuota(t *testing.T, c *testConsole, account string, remaining float64, credits string) {
	t.Helper()
	var accounts []struct {
		Account, Credits string
		Windows          []struct {
			Remaining float64 `json:"remaining_percent"`
		}
	}
	c.get("/api/accounts", &accounts)
	for _, a := range accounts {
		if a.Account == account && a.Credits == credits {
			for _, w := range a.Windows {
				if w.Remaining == remaining {
					return
				}
			}
		}
	}
	t.Fatalf("expected %g%% and %s credits for %s, got %+v", remaining, credits, account, accounts)
}

// Behavior 60: refreshing configured models shows available options and identifies a model that dropped its configured effort.
func TestAccountRefreshModels(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	accountSettings(t, home, accountRoles(accountTarget("codex", "chat")))
	accountWriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth.json"), accountOAuth("codex"))
	var dropped atomic.Bool
	model := accountServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/models" {
			http.NotFound(w, r)
			return
		}
		efforts := `{"effort":"high"},{"effort":"low"}`
		if dropped.Load() {
			efforts = `{"effort":"high"}`
		}
		fmt.Fprintf(w, `{"models":[{"slug":"chat","context_window":100000,"supported_reasoning_levels":[%s],"service_tiers":[{"id":"priority"}]}]}`, efforts)
	})
	models := func() (string, error) {
		out, err := childCLI(t, home, profile, model, "models", "codex").CombinedOutput()
		return string(out), err
	}
	out, err := models()
	if err != nil || !strings.Contains(out, "codex/chat") || !strings.Contains(out, "low") || !strings.Contains(out, "high") || !strings.Contains(out, "priority") {
		t.Fatalf("model options: %v: %s", err, out)
	}
	dropped.Store(true)
	out, err = models()
	if err == nil || !strings.Contains(out, "codex/chat") || !strings.Contains(out, "지원하지") || !strings.Contains(out, "low") || !strings.Contains(out, "high") {
		t.Fatalf("unsupported effort: %v: %s", err, out)
	}
}

// Behavior 65: logging out an account clears its login status when the same home is queried again.
func TestAccountLogout(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	for _, suffix := range []string{"", "-2"} {
		account := accountOAuth("codex")
		account["email"] = "reader" + suffix + "@example.invalid"
		account["account_id"] = "reader" + suffix
		account["access_token"] = "credential" + suffix
		accountWriteJSON(t, filepath.Join(profile, ".theora", "secrets", "codex-auth"+suffix+".json"), account)
	}
	if out, err := childCLI(t, home, profile, "", "logout", "codex").CombinedOutput(); err != nil {
		t.Fatalf("logout: %v: %s", err, out)
	}
	out, err := childCLI(t, home, profile, "", "status").CombinedOutput()
	if err != nil || strings.Contains(string(out), "reader@example.invalid") || !strings.Contains(string(out), "reader-2@example.invalid") {
		t.Fatalf("status after logout: %v: %s", err, out)
	}
}
