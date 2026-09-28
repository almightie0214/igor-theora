package bridge

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/web"
)

func TestLocalAPIAllEmbeddedBrowserModulesAreServed(t *testing.T) {
	api, _, _ := localAPIFixture(t, false)
	entries, err := web.Assets.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".js") && !strings.HasSuffix(entry.Name(), ".css") {
			continue
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1456/"+entry.Name(), nil))
		media := "text/javascript"
		if strings.HasSuffix(entry.Name(), ".css") {
			media = "text/css"
		}
		if w.Code != http.StatusOK || w.Body.Len() == 0 || !strings.HasPrefix(w.Header().Get("Content-Type"), media) {
			t.Errorf("browser dependency %s: status %d content-type %q", entry.Name(), w.Code, w.Header().Get("Content-Type"))
		}
	}
}

func TestLocalAPIUIShell(t *testing.T) {
	api, _, _ := localAPIFixture(t, false)
	for _, path := range []string{"/display-preferences.js", "/panel-resize.js", "/panels.css", "/", "/shell.js", "/main.js", "/shell.css", "/themes.css", "/tasks.js", "/task-list.js", "/tasks-model.js", "/task-graph.js", "/task-graph-model.js", "/projection-status.js", "/graph-viewport.js", "/graph-fullscreen.js", "/scope.js", "/scope-model.js", "/rotation-settings.js", "/rotation-settings-model.js"} {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1456"+path, nil)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != http.StatusOK || w.Body.Len() == 0 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("missing shell security headers: %v", w.Header())
		}
	}
}

func TestLocalAPIUIShellHeadAndRevocation(t *testing.T) {
	api, token, _ := localAPIFixture(t, false)
	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "http://127.0.0.1:1456/", nil))
	if w.Code != http.StatusOK || w.Body.Len() != 0 {
		t.Fatalf("HEAD: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1456/", nil))
	if strings.Contains(w.Body.String(), token) || strings.Contains(w.Body.String(), api.config.Principal) {
		t.Fatal("shell leaked host session data")
	}
	api.Close()
	w = httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:1456/", nil))
	if w.Code != http.StatusGone {
		t.Fatalf("closed shell: %d", w.Code)
	}
}

func TestLocalAPIUIShellDoesNotBypassAuthority(t *testing.T) {
	api, _, _ := localAPIFixture(t, false)
	for _, tc := range []struct{ path, host, site, method string }{
		{"/api/execution/query", "127.0.0.1:1456", "", "POST"},
		{"/shell.js?token=secret", "127.0.0.1:1456", "", "GET"},
		{"/shell.js", "attacker.invalid", "", "GET"},
		{"/", "127.0.0.1:1456", "cross-site", "GET"},
		{"/shell.js", "127.0.0.1:1456", "", "POST"},
		{"/package.json", "127.0.0.1:1456", "", "GET"},
		{"/test-list.html", "127.0.0.1:1456", "", "GET"},
		{"/test-list-page.js", "127.0.0.1:1456", "", "GET"},
		{"/serve-list-test.mjs", "127.0.0.1:1456", "", "GET"},
	} {
		r := httptest.NewRequest(tc.method, "http://127.0.0.1:1456"+tc.path, nil)
		r.Host = tc.host
		r.Header.Set("Sec-Fetch-Site", tc.site)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code < 400 {
			t.Fatalf("unsafe shell request accepted: %+v", tc)
		}
	}
}
