package provider_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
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

func TestLoadModelSettings(t *testing.T) {
	home := accountHome(t, false)
	const target = `[{"provider":"codex","model":"m","effort":"high","service_tier":"default"}]`
	const reader = `[{"provider":"codex","model":"m","effort":"low","service_tier":"priority"}]`
	put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s,"reader":%[2]s}}`, target, reader))
	for _, tc := range []struct {
		name           string
		efforts, tiers []string
		want           string
	}{
		{"unknown", nil, nil, ""},
		{"supported", []string{"high", "low"}, []string{"priority"}, ""},
		{"effort", []string{"high"}, nil, `roles.reader: codex/m는 effort "low"를 지원하지 않습니다(지원: high)`},
		{"tier", nil, []string{}, `roles.reader: codex/m는 service_tier "priority"를 지원하지 않습니다(지원: 없음)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newStore()
			db.models["codex"] = map[string]codex.Model{"m": {Window: 500, Efforts: tc.efforts, ServiceTiers: tc.tiers}}
			_, err := provider.Load(home, nil, nil, db)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || err.Error() != tc.want {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}

func TestCompleteChecksFreshModel(t *testing.T) {
	home := accountHome(t, false)
	const targets = `[{"provider":"codex","model":"m","effort":"high"},{"provider":"codex","model":"fallback","effort":"low"}]`
	put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s}}`, targets))
	for _, tc := range []struct {
		name, fields string
		rejected     bool
	}{
		{"disabled", `,"capabilities":{"effort":{"high":{"supported":true},"supported":false}}`, true},
		{"empty", `,"supported_reasoning_levels":[],"capabilities":{"effort":{"high":{"supported":true}}}`, true},
		{"unknown", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var lists, posts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/models":
					lists.Add(1)
					fmt.Fprintf(w, `{"data":[{"id":"m","context_length":1000%s},{"id":"fallback","context_length":1000}]}`, tc.fields)
				case "/v1/responses":
					posts.Add(1)
					fmt.Fprint(w, completed)
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
				}
			}))
			defer server.Close()
			addr, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			roles, err := provider.Load(home, nil, &http.Client{Transport: localCatalog{addr}}, newStore())
			if err != nil {
				t.Fatal(err)
			}
			res, err := roles.Implementer.Complete(t.Context(), codex.Request{})
			if lists.Load() != 1 {
				t.Fatalf("catalog calls %d", lists.Load())
			}
			if tc.rejected {
				if err == nil || !strings.Contains(err.Error(), `roles.implementer: codex/m는 effort "high"를 지원하지 않습니다(지원: 없음)`) || posts.Load() != 0 || len(res.Tried) != 0 {
					t.Fatalf("rejected: requests %d, response %+v, err %v", posts.Load(), res, err)
				}
			} else if err != nil || posts.Load() != 1 || res.Model != "m" {
				t.Fatalf("unknown: requests %d, response %+v, err %v", posts.Load(), res, err)
			}
		})
	}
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
