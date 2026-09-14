package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func localAPIFixture(t *testing.T, mutate bool) (*LocalAPI, string, *bridgeRuntime) {
	t.Helper()
	return localAPICapacityFixture(t, mutate, 1)
}

func localAPICapacityFixture(t *testing.T, mutate bool, capacity int, development ...*ProjectDevelopmentConfig) (*LocalAPI, string, *bridgeRuntime) {
	t.Helper()
	config := resolvedTestConfig(t, t.TempDir())
	config.ExecutionCapacity = capacity
	rt, err := openRuntime(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close() })
	cfg := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "policy-v1", Mutations: mutate, Administrator: true,
		CrewCeiling: flow.ExecutionLimits{Concurrency: 2}, ProjectCeiling: flow.ExecutionLimits{Concurrency: 2}}
	if len(development) > 0 {
		cfg.Development = development[0]
	}
	api, token, err := rt.newLocalAPI(cfg, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	return api, token, rt
}

func localRequest(t *testing.T, api *LocalAPI, token, route string, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1456"+route, bytes.NewReader(raw))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Origin", "http://127.0.0.1:1456")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	return w
}

func TestLocalAPISecurity(t *testing.T) {
	api, token, _ := localAPIFixture(t, true)
	for _, tc := range []struct {
		name, header, value string
		status              int
	}{
		{"missing-session", "Authorization", "", 401},
		{"wrong-session", "Authorization", "Bearer wrong", 401},
		{"foreign-origin", "Origin", "https://attacker.invalid", 403},
		{"missing-origin", "Origin", "", 403},
		{"cross-site", "Sec-Fetch-Site", "cross-site", 403},
		{"dns-rebinding", "Host", "attacker.invalid", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://127.0.0.1:1456/api/flow/control/query", bytes.NewBufferString(`{"Project":"project"}`))
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Origin", "http://127.0.0.1:1456")
			r.Header.Set("Content-Type", "application/json")
			if tc.header == "Host" {
				r.Host = tc.value
			} else {
				r.Header.Set(tc.header, tc.value)
			}
			w := httptest.NewRecorder()
			api.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("session response cached")
			}
		})
	}
	api.Close()
	if w := localRequest(t, api, token, "/api/flow/control/query", map[string]string{"Project": "project"}); w.Code != 410 {
		t.Fatalf("closed session: %d", w.Code)
	}
}

func TestLocalAPIReadOnlyAndProjectFence(t *testing.T) {
	api, token, rt := localAPIFixture(t, false)
	c := flow.SetExecutionPausedCommand{Project: "project", CommandID: "pause", Paused: true, Reason: "operator pause"}
	if w := localRequest(t, api, token, "/api/flow/control", c); w.Code != 403 {
		t.Fatalf("mutation: %d %s", w.Code, w.Body.String())
	}
	if w := localRequest(t, api, token, "/api/flow/control/query", map[string]string{"Project": "project"}); w.Code != 200 {
		t.Fatalf("query: %d %s", w.Code, w.Body.String())
	}
	if w := localRequest(t, api, token, "/api/flow/control/query", map[string]string{"Project": "foreign"}); w.Code != 403 {
		t.Fatalf("foreign query: %d", w.Code)
	}
	current, err := rt.root.flow.QueryExecutionScope(context.Background(), "project")
	if err != nil || current.Revision != 0 {
		t.Fatalf("query mutated scope: %+v %v", current, err)
	}
}
