package provider_test

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestLogoutReservesNumber(t *testing.T) {
	testdir.Home(t)
	dir := filepath.Join(profileHome(), "secrets")
	login := func(key string) {
		t.Helper()
		if err := provider.Login(t.Context(), dir, "coral", strings.NewReader(key), io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	login("first")
	login("second")
	if id, err := provider.Logout(t.Context(), dir, "coral-2"); id != "coral" || err != nil {
		t.Fatal(id, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "coral-auth-2.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("credential: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "coral-auth-2.used")); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "accounts.json")); err != nil || strings.TrimSpace(string(data)) != `{"coral":["coral"]}` {
		t.Fatalf("order %s, err %v", data, err)
	}
	if _, err := provider.Logout(t.Context(), dir, "coral-2"); err == nil || err.Error() != "없는 계정: coral-2" {
		t.Fatalf("missing key: %v", err)
	}
	login("third")
	rows, err := provider.Accounts(dir)
	if err != nil || len(rows) != 2 || rows[0].Key != "coral" || rows[1].Key != "coral-3" || rows[1].Kind != "api_key" {
		t.Fatal(rows, err)
	}
}

func TestCheckRoles(t *testing.T) {
	first := config.Target{Provider: "codex", Model: "m", Effort: "high"}
	for _, second := range []config.Target{
		first, {Provider: "agy", Model: "m", Effort: "high"},
		{Provider: "claude", Model: "m", Effort: "high", ServiceTier: "default"},
		{Provider: "claude", Model: "m"}, {Provider: "claude", Effort: "high"},
	} {
		required := []config.Target{first}
		roles := config.Roles{Orchestrator: required, Reviewer: required, Implementer: []config.Target{first, second}}
		if err := provider.CheckRoles(roles); err == nil || !strings.Contains(err.Error(), "roles.implementer") || !strings.Contains(err.Error(), "2") {
			t.Fatalf("target %+v: %v", second, err)
		}
	}
}

func TestRefreshQuotas(t *testing.T) {
	accountHome(t, true)
	dir := filepath.Join(profileHome(), "secrets")
	put(t, dir, "accounts.json", `{"codex":["codex-2","codex"]}`)
	put(t, dir, "hive-auth.json", `{"provider":"hive","api_key":"hive-key"}`)
	states := newStore()
	rejected := provider.State{RejectedStatus: 401, RejectedRevision: "rejected"}
	full := codex.Quota{Plan: "known", Windows: []codex.QuotaWindow{{Label: "1h", UsedPercent: 100, ResetsAt: time.Now().Add(time.Hour)}}}
	if err := states.Save("codex", "codex-2", full, rejected); err != nil {
		t.Fatal(err)
	}
	var calls []string
	client := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		key := r.Header.Get("Authorization")
		calls = append(calls, key)
		if key == "Bearer B" {
			return reply(200, `{"rate_limit":{"primary_window":{"used_percent":25,"limit_window_seconds":3600}},"credits":{"balance":"12.5"}}`)
		}
		return reply(403, `{"private_key":"unpublished-value"}`)
	})}
	failures, err := provider.RefreshQuotas(t.Context(), dir, client, states)
	if err != nil || !slices.Equal(calls, []string{"Bearer B", "Bearer A"}) {
		t.Fatal(calls, err)
	}
	if len(failures) != 1 || failures["codex"] == "" || strings.Contains(failures["codex"], "unpublished-value") {
		t.Fatal(failures)
	}
	q, state, ok := states.Load("codex", "codex-2")
	if !ok || state != rejected || q.Plan != "known" || q.Credits != "12.5" || len(q.Windows) != 1 || q.Windows[0].UsedPercent != 25 {
		t.Fatal(q, state)
	}
}
