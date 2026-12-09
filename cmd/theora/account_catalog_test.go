package main_test

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// A picker can list the registered judges and discover a provider through its first working account.
func TestConsoleModelCatalogAccounts(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	calls := make(chan string, 12)
	started, release := make(chan struct{}, 1), make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	var refuse, hold atomic.Bool
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "inference.coralbricks.ai" || r.URL.Path != "/v1/models" {
			t.Errorf("unexpected catalog request: %s%s", r.Host, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		calls <- key
		if hold.Load() {
			started <- struct{}{}
			select {
			case <-release:
			case <-time.After(8 * time.Second):
				t.Error("account change waited for the provider lookup")
			}
		}
		if key == "first" {
			if refuse.Load() {
				http.Error(w, "unavailable", 503)
				return
			}
			io.WriteString(w, `{"data":[]}`)
			return
		}
		io.WriteString(w, `{"data":[{"id":"catalog-model","context_window":12345}]}`)
	})
	defer finish()
	c := startConsole(t, home, profile, server)
	checkFixedModels(t, c, profile)
	register := func(key string) {
		c.call("POST", "/api/accounts", map[string]string{"provider": "coral", "key": key}, 200)
	}
	register("first")
	register("second")
	refresh := func() []byte {
		return c.call("POST", "/api/models/refresh", map[string]string{"provider": "coral"}, 200)
	}
	if got := string(refresh()); !strings.Contains(got, `"models":[]`) || strings.Contains(got, `"error"`) {
		t.Fatalf("empty catalog: %s", got)
	}
	checkModelCalls(t, calls, "first")
	var status struct {
		Cached []string `json:"cached_providers"`
	}
	c.get("/api/settings/roles", &status)
	if !slices.Contains(status.Cached, "coral") {
		t.Fatal("successful empty catalog was not retained")
	}
	checkManualEntryInEmptyCatalog(t, c)
	refuse.Store(true)
	if got := string(refresh()); !strings.Contains(got, "catalog-model") {
		t.Fatalf("fallback catalog: %s", got)
	}
	checkModelCalls(t, calls, "first", "second")
	hold.Store(true)
	refuse.Store(false)
	done := make(chan []byte, 1)
	go func() { done <- refresh() }()
	receive(t, started, nil, "catalog request")
	register("third")
	c.call("PUT", "/api/accounts/order", map[string]any{"provider": "coral", "accounts": []string{"coral-3", "coral-2", "coral"}}, 200)
	for _, key := range []string{"coral-3", "coral-2", "coral"} {
		c.call("DELETE", "/api/accounts/"+key, nil, 200)
	}
	finish()
	if got := string(receive(t, done, nil, "catalog after logout")); !strings.Contains(got, `"error"`) {
		t.Fatalf("lookup of removed account: %s", got)
	}
	c.get("/api/settings/roles", &status)
	if slices.Contains(status.Cached, "coral") {
		t.Fatal("logout left completed lookup behind")
	}
	if got := string(c.call("GET", "/api/models", nil, 200)); strings.Contains(got, `"provider":"coral"`) {
		t.Fatalf("stale provider models after logout: %s", got)
	}
}

func checkManualEntryInEmptyCatalog(t *testing.T, c *testConsole) {
	t.Helper()
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": allRoles(modelTarget("coral", "manual"))}, 200)
	type row struct {
		Provider, Model string
		ManualOnly      bool `json:"manual_only"`
	}
	var rows []row
	c.get("/api/models", &rows)
	if !slices.ContainsFunc(rows, func(r row) bool { return r.Provider == "coral" && r.Model == "manual" && r.ManualOnly }) {
		t.Fatalf("missing manual-only row: %+v", rows)
	}
}

func checkFixedModels(t *testing.T, c *testConsole, profile string) {
	t.Helper()
	testdir.Write(t, filepath.Join(profile, ".theora", "secrets", "typesafe-auth.json"), "{")
	if got := string(c.call("POST", "/api/models/refresh", map[string]string{"provider": "typesafe"}, 200)); !strings.Contains(got, `"error"`) || strings.Contains(got, "jev-preview") {
		t.Fatalf("fixed catalog without a usable credential: %s", got)
	}
	for id, names := range map[string][]string{"typesafe": {"jev-latest", "jev-preview"}, "google": {"gemini-decision-1"}} {
		c.call("POST", "/api/accounts", map[string]string{"provider": id, "key": "judge-fixture-" + id}, 200)
		var result struct {
			Models []struct{ Provider, Model string }
			Error  string
		}
		body := c.call("POST", "/api/models/refresh", map[string]string{"provider": id}, 200)
		if err := json.Unmarshal(body, &result); err != nil || result.Error != "" {
			t.Fatalf("fixed catalog: %s", body)
		}
		var got []string
		for _, row := range result.Models {
			if row.Provider != id {
				t.Fatalf("wrong provider %+v", row)
			}
			got = append(got, row.Model)
		}
		if !slices.Equal(got, names) {
			t.Fatalf("%s catalog: %v", id, got)
		}
	}
}

func checkModelCalls(t *testing.T, calls chan string, want ...string) {
	t.Helper()
	var got []string
	for len(calls) > 0 {
		got = append(got, <-calls)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("queried accounts %q, want %q", got, want)
	}
}
