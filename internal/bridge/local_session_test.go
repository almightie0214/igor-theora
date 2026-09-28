package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalBypassStillFencesRequests(t *testing.T) {
	base, _, rt := localAPIFixture(t)
	config := base.config
	config.LocalAuthBypass = true
	api, token, err := rt.newLocalAPI(config, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer api.Close()
	for _, tc := range []struct {
		name, path, origin, host, peer, site, method, body string
		status                                             int
	}{
		{"bootstrap", "/api/local-session", "http://127.0.0.1:1456", "127.0.0.1:1456", "127.0.0.1:5000", "same-origin", "POST", `{}`, 200},
		{"query", "/api/flow/tasks/query", "http://127.0.0.1:1456", "127.0.0.1:1456", "127.0.0.1:5000", "same-origin", "POST", `{"Project":"project"}`, 200},
		{"foreign-origin", "/api/local-session", "http://attacker.invalid", "127.0.0.1:1456", "127.0.0.1:5000", "", "POST", `{}`, 403},
		{"missing-origin", "/api/local-session", "", "127.0.0.1:1456", "127.0.0.1:5000", "", "POST", `{}`, 403},
		{"rebinding", "/api/local-session", "http://127.0.0.1:1456", "attacker.invalid", "127.0.0.1:5000", "", "POST", `{}`, 403},
		{"remote-peer", "/api/local-session", "http://127.0.0.1:1456", "127.0.0.1:1456", "192.0.2.1:5000", "", "POST", `{}`, 403},
		{"cross-site", "/api/local-session", "http://127.0.0.1:1456", "127.0.0.1:1456", "127.0.0.1:5000", "cross-site", "POST", `{}`, 403},
		{"get", "/api/local-session", "http://127.0.0.1:1456", "127.0.0.1:1456", "127.0.0.1:5000", "", "GET", ``, 405},
		{"project", "/api/flow/tasks/query", "http://127.0.0.1:1456", "127.0.0.1:1456", "127.0.0.1:5000", "", "POST", `{"Project":"other"}`, 403},
		{"operator", "/api/flow/control", "http://127.0.0.1:1456", "127.0.0.1:1456", "127.0.0.1:5000", "", "POST", `{"Project":"project","CommandID":"bypass-pause","Paused":true,"Reason":"trusted local operator"}`, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "http://127.0.0.1:1456"+tc.path, strings.NewReader(tc.body))
			r.Host, r.RemoteAddr = tc.host, tc.peer
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Sec-Fetch-Site", tc.site)
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			api.ServeHTTP(w, r)
			if w.Code != tc.status || strings.Contains(w.Body.String(), token) {
				t.Fatalf("unexpected status or credential disclosure: %d", w.Code)
			}
		})
	}
}

func TestLocalBypassRequiresHostOptIn(t *testing.T) {
	api, _, _ := localAPIFixture(t)
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1456/api/local-session", strings.NewReader(`{}`))
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("Origin", "http://127.0.0.1:1456")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatal("default host allowed unauthenticated bootstrap")
	}
	_, _, err := StartLocalAPI(context.Background(), Config{DataDir: t.TempDir()}, LocalAPIConfig{ListenPort: -1})
	if err == nil {
		t.Fatal("invalid port accepted")
	}
}
