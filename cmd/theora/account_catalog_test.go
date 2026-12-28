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

	"github.com/almightie0214/igor-theora/core/config"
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
func (c *testConsole) heldRefresh(path string, started <-chan struct{}, release chan struct{}, action func()) []byte {
	c.t.Helper()
	done := make(chan struct{})
	var result []byte
	var err error
	go func() {
		defer close(done)
		result, err = c.request("POST", path, nil, 200)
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

// A picker lists the registered judges and discovers a provider through its first working account.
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
	refresh := func() string { return string(c.call("POST", usedModelsPath+"/refresh", nil, 200)) }
	if got := refresh(); strings.Contains(got, `"coral"`) {
		t.Fatalf("empty catalog: %s", got)
	}
	checkManualEntryInEmptyCatalog(t, c)
	refuse.Store(true)
	if got := refresh(); !strings.Contains(got, "catalog-model") {
		t.Fatalf("fallback catalog: %s", got)
	}
	hold.Store(true)
	refuse.Store(false)
	result := c.heldRefresh(usedModelsPath+"/refresh", started, release, func() {
		register("third")
		c.call("PUT", "/api/accounts/order", map[string]any{"group": "coral", "accounts": []string{"coral-3", "coral-2", "coral"}}, 200)
		for _, key := range []string{"coral-3", "coral-2", "coral"} {
			c.call("DELETE", "/api/accounts/"+key, nil, 200)
		}
	})
	if got := string(result); !strings.Contains(got, `"problems":{"coral":`) {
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

// The models that only judge are used models that a person can turn off, and no conversation can pick one.
func checkFixedModels(t *testing.T, c *testConsole, profile string) {
	t.Helper()
	testdir.Write(t, filepath.Join(profile, ".theora", "secrets", "typesafe-auth.json"), "{")
	listed := func() (names []string) {
		t.Helper()
		var choices struct {
			Models []struct {
				Provider, Model string
				Used            bool
				JudgeOnly       bool `json:"judge_only"`
			}
			Problems map[string]string
		}
		if data := c.call("POST", usedModelsPath+"/refresh", nil, 200); json.Unmarshal(data, &choices) != nil || len(choices.Problems) != 0 {
			t.Fatalf("fixed catalog: %s", data)
		}
		for _, m := range choices.Models {
			if m.Used && m.JudgeOnly {
				names = append(names, m.Provider+"/"+m.Model)
			}
		}
		return names
	}
	if got := listed(); len(got) != 0 {
		t.Fatalf("fixed catalog without a usable credential: %v", got)
	}
	for _, id := range []string{"typesafe", "google"} {
		c.call("POST", "/api/accounts", map[string]string{"provider": id, "key": "judge-fixture-" + id}, 200)
	}
	if got := listed(); !slices.Equal(got, []string{"google/gemini-decision-1", "typesafe/jev-latest", "typesafe/jev-preview"}) {
		t.Fatalf("judge models: %v", got)
	}
	off := func(model string, status int) {
		t.Helper()
		c.call("PUT", usedModelsPath, map[string]any{"models": []config.ModelName{{Provider: "typesafe", Model: model}}, "used": false}, status)
	}
	roles := config.Roles{Judge: []config.Target{{Provider: "typesafe", Model: "jev-latest"}}}
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 200)
	off("jev-latest", 400)
	off("jev-preview", 200)
	if got := listed(); !slices.Equal(got, []string{"google/gemini-decision-1", "typesafe/jev-latest"}) {
		t.Fatalf("judge models after turning one off: %v", got)
	}
	chat := map[string]any{"text": "Hello", "model": config.Target{Provider: "typesafe", Model: "jev-latest"}}
	if got := string(c.call("POST", "/api/conversations", chat, 400)); !strings.Contains(got, "사용 모델 목록에 없어") {
		t.Fatalf("conversation with a judge model: %s", got)
	}
}
