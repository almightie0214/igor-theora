package provider_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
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

// An unsupported effort or tier fails only that target: other roles keep working
// and the role moves on to its next target.
func TestModelSettingsPerTarget(t *testing.T) {
	home := accountHome(t, false)
	put(t, home, "config/theora.json", `{"roles":{
		"orchestrator":[{"provider":"codex","model":"m","effort":"high"}],
		"implementer":[{"provider":"codex","model":"m","effort":"high"}],
		"reviewer":[{"provider":"codex","model":"m","effort":"high"}],
		"reader":[{"provider":"codex","model":"m","effort":"low"},{"provider":"codex","model":"fallback","effort":"low"}],
		"assistant":[{"provider":"codex","model":"m","effort":"high","service_tier":"flex"}]}}`)
	const rejected = `roles.assistant: codex/m는 service_tier "flex"를 지원하지 않습니다(지원: priority)`
	known := map[string]codex.Model{"m": {Window: 1000, Efforts: []string{"high"}, ServiceTiers: []string{"priority"}}, "fallback": {Window: 1000}}
	for _, tc := range []struct {
		name, listed, assistantErr string
		saved                      map[string]codex.Model
		requests                   []string
	}{
		{"saved", "", rejected, known, []string{"m", "fallback"}},
		{"fresh", `,"supported_reasoning_levels":[{"effort":"high"}],"service_tiers":[{"id":"priority"}]`, rejected, nil, []string{"m", "fallback"}},
		{"unknown", "", "", nil, []string{"m", "m", "m"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lists, asked, client := modelServer(t, tc.listed)
			db := newStore()
			if tc.saved != nil {
				db.models["codex"] = tc.saved
			}
			roles, err := provider.Load(home, nil, client, db)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range []*provider.Role{roles.Implementer, roles.Reader} {
				if _, err := r.Complete(t.Context(), codex.Request{}); err != nil {
					t.Fatal(err)
				}
			}
			_, err = roles.Assistant.Complete(t.Context(), codex.Request{})
			if (tc.assistantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tc.assistantErr)) {
				t.Fatalf("assistant: %v", err)
			}
			if !reflect.DeepEqual(*asked, tc.requests) || (tc.saved != nil && lists.Load() != 0) {
				t.Fatalf("requests %v, catalog fetches %d", *asked, lists.Load())
			}
		})
	}
}

// modelServer serves a catalog with models m and fallback and records the model of each response request.
func modelServer(t *testing.T, listed string) (*atomic.Int32, *[]string, *http.Client) {
	var lists atomic.Int32
	var mu sync.Mutex
	asked := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			lists.Add(1)
			fmt.Fprintf(w, `{"data":[{"id":"m","context_length":1000%s},{"id":"fallback","context_length":1000}]}`, listed)
		case "/v1/responses":
			var body struct{ Model string }
			json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			asked = append(asked, body.Model)
			mu.Unlock()
			fmt.Fprint(w, completed)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	addr, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &lists, &asked, &http.Client{Transport: localCatalog{addr}}
}

func TestWindow(t *testing.T) {
	home := accountHome(t, true)
	db := newStore()
	previous := codex.Model{Window: 500, Efforts: []string{"low"}, ServiceTiers: []string{}}
	db.models["codex"] = map[string]codex.Model{"prior": previous}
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
		fmt.Fprint(w, `{"models":[{"slug":"m","max_context_window":4096},{"slug":"other","max_context_window":8192},{"slug":"unknown"},{"slug":"prior","context_window":2000}]}`)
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
	want := map[string]codex.Model{"m": {Window: 4096}, "other": {Window: 8192}, "prior": previous}
	if err != nil || !reflect.DeepEqual(saved, want) {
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
