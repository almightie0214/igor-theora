package provider_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/provider"
)

type localCatalog struct{ server *url.URL }

func (local localCatalog) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = local.server.Scheme, local.server.Host
	return http.DefaultTransport.RoundTrip(req)
}

func TestWindow(t *testing.T) {
	home := accountHome(t, true)
	db := openStore(t, home)
	quota := codex.Quota{Windows: []codex.QuotaWindow{{UsedPercent: 100, ResetsAt: time.Now().Add(time.Hour)}}}
	if err := db.Save("codex", "codex", quota, provider.State{}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	var offline atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/backend-api/codex/models" || r.Header.Get("Authorization") != "Bearer B" {
			t.Errorf("unexpected catalog request %s %s %s", r.Method, r.URL, r.Header.Get("Authorization"))
		}
		if offline.Load() {
			http.Error(w, "unavailable", 503)
			return
		}
		fmt.Fprint(w, `{"models":[{"slug":"m","max_context_window":4096},{"slug":"other","max_context_window":8192},{"slug":"unknown"}]}`)
	}))
	defer server.Close()
	addr, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	load := func() provider.Roles {
		t.Helper()
		roles, err := provider.Load(home, io.Discard, &http.Client{Transport: localCatalog{addr}}, db)
		if err != nil {
			t.Fatal(err)
		}
		return roles
	}
	check := func(role *provider.Role, model string, size int, count int32) {
		t.Helper()
		got, err := role.Window(t.Context(), "codex", model)
		if got != size || (err != nil) != (size == 0) || calls.Load() != count {
			t.Fatalf("%s window=%d calls=%d err=%v", model, got, calls.Load(), err)
		}
	}
	roles := load()
	check(roles.Implementer, "m", 4096, 1)
	check(roles.Reviewer, "other", 8192, 1)
	saved, err := db.LoadModels(t.Context(), "codex")
	if err != nil || saved["m"] != 4096 || saved["other"] != 8192 || len(saved) != 2 {
		t.Fatalf("stored %v, %v", saved, err)
	}
	offline.Store(true)
	roles = load()
	check(roles.Reviewer, "m", 4096, 1)
	check(roles.Implementer, "unknown", 0, 2)
	put(t, home, "config/theora.json", `{"roles":{"orchestrator":[{"provider":"codex","model":"m","effort":"low"}],"implementer":[{"provider":"codex","model":"missing","effort":"high"}],"reviewer":[{"provider":"codex","model":"m","effort":"low"}]}}`)
	if _, err := load().Implementer.Complete(t.Context(), codex.Request{}); err == nil || calls.Load() != 3 {
		t.Fatalf("model started without window: %v, calls %d", err, calls.Load())
	}
}
