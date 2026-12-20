package main_test

import (
	"context"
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

func holdProvider(t *testing.T, r *http.Request, started chan<- struct{}, release <-chan struct{}) bool {
	t.Helper()
	select {
	case started <- struct{}{}:
	default:
	}
	select {
	case <-release:
		return true
	case <-r.Context().Done():
		t.Error("provider request ended before the concurrent account operation")
		return false
	}
}

// Keep the provider blocked until the other account operation actually finishes.
// The HTTP transport watches both requests. Only the test goroutine reports fatal errors.
func (c *testConsole) heldRefresh(path string, body any, started <-chan struct{}, release chan struct{}, action func()) []byte {
	c.t.Helper()
	done := make(chan struct{})
	var result []byte
	var err error
	go func() {
		defer close(done)
		result, err = c.request("POST", path, body, 200)
	}()
	finish := sync.OnceFunc(func() {
		close(release)
		<-done
	})
	defer finish()
	ctx, cancel := testdir.IdleContext[struct{}](c.t.Context(), nil, 30*time.Second, c.activity)
	defer cancel()
	select {
	case <-started:
	case <-done:
		c.t.Fatalf("refresh ended before the provider request: %v", err)
	case <-ctx.Done():
		c.t.Fatalf("waiting for provider request: %v", context.Cause(ctx))
	}
	cancel()
	action()
	select {
	case <-done:
		c.t.Fatalf("refresh ended before provider release: %v", err)
	default:
	}
	finish()
	if err != nil {
		c.t.Fatal(err)
	}
	return result
}

// A picker can list the registered judges and discover a provider through its first working account.
func TestConsoleModelCatalogAccounts(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	started, release := make(chan struct{}, 1), make(chan struct{})
	var refuse, hold atomic.Bool
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "inference.coralbricks.ai" || r.URL.Path != "/v1/models" {
			t.Errorf("unexpected catalog request: %s%s", r.Host, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if hold.Load() {
			if !holdProvider(t, r, started, release) {
				return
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
	checkManualEntryInEmptyCatalog(t, c)
	refuse.Store(true)
	if got := string(refresh()); !strings.Contains(got, "catalog-model") {
		t.Fatalf("fallback catalog: %s", got)
	}
	hold.Store(true)
	refuse.Store(false)
	result := c.heldRefresh("/api/models/refresh", map[string]string{"provider": "coral"}, started, release, func() {
		register("third")
		c.call("PUT", "/api/accounts/order", map[string]any{"provider": "coral", "accounts": []string{"coral-3", "coral-2", "coral"}}, 200)
		for _, key := range []string{"coral-3", "coral-2", "coral"} {
			c.call("DELETE", "/api/accounts/"+key, nil, 200)
		}
	})
	if got := string(result); !strings.Contains(got, `"error"`) {
		t.Fatalf("lookup of removed account: %s", got)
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
