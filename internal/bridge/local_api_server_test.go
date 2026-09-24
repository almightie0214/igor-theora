package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestLocalAPIListenerCancellationAndReopen(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	config := resolvedTestConfig(t, t.TempDir())
	apiConfig := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "policy-v1"}
	s, token, err := StartLocalAPI(ctx, config, apiConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	address, err := url.Parse(s.Origin)
	if err != nil || address.Hostname() != "127.0.0.1" {
		t.Fatalf("non-loopback: %s", s.Origin)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	request, err := http.NewRequest("POST", s.Origin+"/api/studio/profiles/query", strings.NewReader(`{"Project":"project"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Origin", s.Origin)
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal(response.Status)
	}
	cancel()
	select {
	case <-s.done:
	case <-time.After(10 * time.Second):
		t.Fatal("cancellation did not close listener/owners")
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, newToken, err := StartLocalAPI(context.Background(), config, apiConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if token == newToken {
		t.Fatal("session survived restart")
	}
}

func TestLocalAPIRejectsMalformedAndUnsafeRoutes(t *testing.T) {
	api, token, _ := localAPIFixture(t, true)
	tests := []struct {
		name, method, route, media, raw string
		status                          int
	}{
		{"get-mutation", "GET", "/api/flow/control", "application/json", `{}`, 405},
		{"form", "POST", "/api/flow/control", "application/x-www-form-urlencoded", `Project=project`, 415},
		{"trailing", "POST", "/api/flow/control", "application/json", `{"Project":"project"} {}`, 400},
		{"invalid-utf8", "POST", "/api/flow/control", "application/json", "{\"Project\":\"project\",\"Reason\":\"\xff\"}", 400},
		{"caller-forgery", "POST", "/api/flow/control", "application/json", `{"Project":"project","Operator":true}`, 400},
		{"client-resources", "POST", "/api/execution/control/preview", "application/json", `{"Project":"project","Kind":"project","Resources":{}}`, 400},
		{"query-token", "POST", "/api/flow/control?token=secret", "application/json", `{"Project":"project"}`, 404},
		{"direct-success", "POST", "/api/flow/settle", "application/json", `{"Project":"project"}`, 404},
		{"claim", "POST", "/api/flow/claim", "application/json", `{"Project":"project"}`, 404},
		{"oversized", "POST", "/api/flow/control", "application/json", strings.Repeat(" ", (4<<20)+1), 413},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, err := http.NewRequest(tc.method, "http://127.0.0.1:1456"+tc.route, strings.NewReader(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Origin", "http://127.0.0.1:1456")
			r.Header.Set("Content-Type", tc.media)
			w := &operatorConsoleResponse{header: make(http.Header), status: 200}
			api.ServeHTTP(w, r)
			if w.status != tc.status {
				t.Fatalf("%d: %s", w.status, w.body.String())
			}
		})
	}
}

func TestLocalAPIAllMutationRoutesRequireAuthority(t *testing.T) {
	api, token, _ := localAPIFixture(t, false)
	for route, entry := range api.routes {
		if !entry.mutation {
			continue
		}
		w := localRequest(t, api, token, route, localQuery{Project: "project"})
		if w.Code != 403 {
			t.Fatalf("%s allowed mutation: %d", route, w.Code)
		}
	}
}

func TestLocalAPISettingsRequireAdministrator(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	c := api.config
	c.Administrator = false
	h, token, err := rt.newLocalAPI(c, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	w := localRequest(t, h, token, "/api/studio/rotation", localRotationCommand{Project: "project"})
	if w.Code != 403 {
		t.Fatal("Project operator mutated global rotation")
	}
	// The unknown authority field is not silently treated as trusted configuration.
	raw, _ := json.Marshal(map[string]any{"Project": "project", "Administrator": true})
	r, _ := http.NewRequest("POST", "http://127.0.0.1:1456/api/studio/rotation", bytes.NewReader(raw))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Origin", "http://127.0.0.1:1456")
	r.Header.Set("Content-Type", "application/json")
	response := &operatorConsoleResponse{header: make(http.Header), status: 200}
	h.ServeHTTP(response, r)
	if response.status != 403 {
		t.Fatal("payload elevated global authority")
	}
}
