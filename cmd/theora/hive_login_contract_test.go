package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestHivePortalLogin(t *testing.T) {
	t.Run("session and signals", casePortalLoginSaved)
	t.Run("invalid accounts", casePortalLoginInvalid)
	t.Run("foreign lock", casePortalLoginLocked)
	t.Run("fixed errors", casePortalLoginErrors)
	t.Run("cancellation joins", casePortalLoginCancel)
	t.Run("independent keys", casePortalLoginKeys)
	t.Run("account actions", func(t *testing.T) {
		runConsoleBrowser(t, consoleModuleDir(t, "hive_login_test.mjs", "console_account_setup.mjs", "console_dom_fixture.mjs"), "hive_login_test.mjs")
	})
}

func newPortalConsole(t *testing.T) (string, *consoleControl, http.Handler, string, context.CancelFunc) {
	dir, _, c, h := writeConsole(t)
	ctx, cancel := context.WithCancel(contractContext(t))
	c.ctx = ctx
	t.Cleanup(func() { cancel(); c.joinPortalLogins() })
	c.engineState = func(context.Context, string) (consoleRow, error) { return consoleRow{"state": "stopped"}, nil }
	c.wakeEngine = func(string, string) {}
	c.openLogin = func(context.Context, string, string) error { return nil }
	c.readCookies = func(context.Context, string) ([]cdpCookie, error) {
		return []cdpCookie{{Name: "hive-portal-production", Value: "portal-secret", Domain: "portal-customer-api.thehive.ai", Path: "/", Expires: -1}}, nil
	}
	path := filepath.Join(settingsDir(dir), "hive-auth.json")
	writeTestFile(t, path, `{"provider":"hive","api_key":"key-for-testing-only"}`)
	session, _ := portalSessionPath(filepath.Dir(path), "hive", "hive")
	return dir, c, h, session, cancel
}

func portalLoginView(t *testing.T, h http.Handler, key string) portalLoginState {
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/settings", nil))
	var view struct {
		Logins map[string]map[string]any `json:"portal_logins"`
	}
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &view) != nil || view.Logins == nil {
		t.Fatal(out.Code, out.Body)
	}
	if strings.Contains(out.Body.String(), "portal-secret") {
		t.Fatal("settings disclosed a cookie")
	}
	login, found := view.Logins[key]
	if !found {
		return portalLoginState{}
	}
	pending, pendingOK := login["pending"].(bool)
	message, errorOK := login["error"].(string)
	if !pendingOK || !errorOK {
		t.Fatal("missing public login fields", login)
	}
	return portalLoginState{Pending: pending, Error: message}
}

func portalPost(t *testing.T, h http.Handler, path, body string, code int) {
	r := consolePost(h, path, body)
	if r.Code != code || strings.Contains(r.Body.String(), "portal-secret") {
		t.Fatal(path, r.Code, r.Body)
	}
}

func casePortalLoginSaved(t *testing.T) {
	for _, running := range []bool{false, true} {
		t.Run(fmt.Sprint(running), func(t *testing.T) {
			dir, c, h, _, _ := newPortalConsole(t)
			// Shared settings must own every portal asset, not the UI project's config.
			shared := t.TempDir()
			writeTestFile(t, filepath.Join(shared, "theora.json"), `{}`)
			writeTestFile(t, projectConfigPath(dir), sharedOwnSettings(t, shared))
			writeTestFile(t, filepath.Join(shared, "hive-auth.json"), `{"provider":"hive","api_key":"shared-key"}`)
			session, _ := portalSessionPath(shared, "hive", "hive")
			c.engineState = func(context.Context, string) (consoleRow, error) {
				if running {
					return consoleRow{"state": "running"}, nil
				}
				return consoleRow{"state": "stopped"}, nil
			}
			wakes := make(chan struct{}, 8)
			c.wakeEngine = func(project, _ string) {
				if project != dir {
					t.Error("wake targeted a different project", project)
				}
				wakes <- struct{}{}
			}
			changes, remove, err := c.signals.subscribeChanges(dir, []string{"login"})
			if err != nil {
				t.Fatal(err)
			}
			defer remove()
			opened, closeWindow := make(chan struct{}), make(chan struct{})
			c.openLogin = func(ctx context.Context, profile, url string) error {
				if profile != portalProfilePath(session) || url != "https://portal.thehive.ai/" {
					t.Error(profile, url)
				}
				close(opened)
				select {
				case <-closeWindow:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			c.now = func() time.Time { return time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC) }
			c.readCookies = portalCookieFixture
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/organization" || r.Header.Get("Cookie") != "hive-portal-production=portal-secret; host-only=host-value; parent=parent-value" || r.Header.Get("Authorization") != "" {
					t.Error("wrong organization request", r.URL, r.Header)
				}
				w.Header().Add("Set-Cookie", "hive-portal-production=rotated-value; Path=/; Max-Age=604800")
				fmt.Fprint(w, `{"data":{"results":[{"id":77,"default":true}]}}`)
			}))
			defer srv.Close()
			c.portalBase = srv.URL
			portalPost(t, h, "/provider/portal", `{"provider":"hive","key":"hive"}`, 202)
			awaitSignal(t, opened)
			awaitSignal(t, changes)
			state := portalLoginView(t, h, "hive")
			if !state.Pending || state.Error != "" {
				t.Fatal(state)
			}
			checkPortalHeld(t, h, session)
			close(closeWindow)
			c.portalWG.Wait()
			awaitSignal(t, changes)
			awaitSignal(t, wakes)
			checkPortalSaved(t, h, session, c.now())
			_, quotaErr := os.Stat(runtimePath(dir, "quota"))
			if running && quotaErr != nil || !running && !errors.Is(quotaErr, os.ErrNotExist) {
				t.Fatal("quota signal", running, quotaErr)
			}
			portalPost(t, h, "/provider/disconnect", `{"provider":"hive","account":"hive"}`, 200)
			for _, path := range []string{filepath.Join(shared, "hive-auth.json"), session, portalProfilePath(session)} {
				assertFileAbsent(t, path)
			}
			portalPost(t, h, "/provider/portal", `{"provider":"hive","key":"hive"}`, 400)
			assertFileAbsent(t, portalProfilePath(session))
		})
	}
}

func portalCookieFixture(context.Context, string) ([]cdpCookie, error) {
	return []cdpCookie{
		{Name: "hive-portal-production", Value: "portal-secret", Domain: ".portal-customer-api.thehive.ai", Path: "/", Expires: -1},
		{Name: "host-only", Value: "host-value", Domain: "portal-customer-api.thehive.ai", Path: "/", Expires: -1},
		{Name: "parent", Value: "parent-value", Domain: ".thehive.ai", Path: "/", Expires: -1},
		{Name: "expired", Value: "expired-value", Domain: ".thehive.ai", Path: "/", Expires: 1},
		{Name: "other-path", Value: "path-value", Domain: ".thehive.ai", Path: "/outside", Expires: -1},
		{Name: "foreign", Value: "foreign-value", Domain: "not-thehive.ai", Path: "/", Expires: -1},
		{Name: "host-parent", Value: "not-for-subdomains", Domain: "thehive.ai", Path: "/", Expires: -1},
		{Name: "partial-label", Value: "not-a-parent", Domain: ".hive.ai", Path: "/", Expires: -1},
	}, nil
}

func checkPortalHeld(t *testing.T, h http.Handler, session string) {
	writeTestFile(t, session, `{"org_id":"old","cookies":[]}`)
	writeTestFile(t, filepath.Join(portalProfilePath(session), "owned"), "profile")
	before := readFileString(t, session)
	portalPost(t, h, "/provider/portal", `{"provider":"hive","key":"hive"}`, 409)
	portalPost(t, h, "/provider/disconnect", `{"provider":"hive","account":"hive"}`, 409)
	if readFileString(t, session) != before || readFileString(t, filepath.Join(portalProfilePath(session), "owned")) != "profile" {
		t.Fatal("refusal changed portal assets")
	}
	if _, err := os.Stat(strings.TrimSuffix(session, ".portal.json") + ".json"); err != nil {
		t.Fatal("credentials removed", err)
	}
}

func checkPortalSaved(t *testing.T, h http.Handler, session string, now time.Time) {
	state := portalLoginView(t, h, "hive")
	if state.Pending || state.Error != "" {
		t.Fatal(state)
	}
	var portal codex.HivePortal
	if err := json.Unmarshal([]byte(readFileString(t, session)), &portal); err != nil {
		t.Fatal(err)
	}
	if portal.Org != "77" || len(portal.Cookies) != 5 || portal.Cookies[0].Value != "rotated-value" || portal.Cookies[1].Name != "host-only" || portal.Cookies[1].Value != "host-value" || !portal.Cookies[0].Expires.Equal(now.Add(7*24*time.Hour)) {
		t.Fatal("wrong saved session")
	}
	assertPrivateFile(t, session)
	for _, row := range consoleRows(t, h, "/api/settings") {
		if row["key"] == "hive" {
			if row["portal"] != true || row["tracked"] != true {
				t.Fatal(row)
			}
			return
		}
	}
	t.Fatal("Hive row missing")
}

func casePortalLoginInvalid(t *testing.T) {
	_, c, h, session, _ := newPortalConsole(t)
	c.openLogin = func(context.Context, string, string) error { t.Error("invalid account opened browser"); return nil }
	consoleAccountFile(t, c.home, "hive", "hive-2", "", "not-an-api-key")
	for _, body := range []string{
		`{"provider":"codex","key":"codex"}`, `{"provider":"hive","key":"codex"}`,
		`{"provider":"hive","key":"../hive"}`, `{"provider":"hive","key":"hive-9"}`,
		`{"provider":"hive","key":"hive-2"}`, `{"provider":"hive","key":"hive","unknown":true}`,
	} {
		portalPost(t, h, "/provider/portal", body, 400)
	}
	assertFileAbsent(t, portalProfilePath(session))
	state := portalLoginView(t, h, "hive")
	if state.Pending {
		t.Fatal(state)
	}
	row := consoleAccount(c.home, "hive", "hive", 1, accountState{})
	if row["portal"] != false {
		t.Fatal(row)
	}
}

func casePortalLoginLocked(t *testing.T) {
	_, _, h, session, _ := newPortalConsole(t)
	release, err := codex.LockFile(contractContext(t), portalLockPath(session))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	}()
	checkPortalHeld(t, h, session)
}

func casePortalLoginErrors(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"unauthenticated", "Hive에 로그인되지 않았습니다"},
		{"rejected with cookie", "Hive 포털에 연결하지 못함"},
		{"organization deadline", "Hive 포털에 연결하지 못함"},
		{"browser missing", "Chrome 또는 Edge를 설치하세요"},
		{"browser private error", "브라우저를 띄우지 못함"},
		{"cookie private error", "브라우저를 띄우지 못함"},
		{"save failed", "Hive 포털 세션을 저장할 수 없음"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, c, h, session, cancel := newPortalConsole(t)
			entered, tick := make(chan struct{}), make(chan struct{})
			client := &http.Client{Transport: portalLoginTransport(func(r *http.Request) (*http.Response, error) {
				close(entered)
				select {
				case <-tick:
					return nil, context.DeadlineExceeded
				case <-r.Context().Done():
					return nil, r.Context().Err()
				}
			})}
			// A local server exercises real response-body handling, including secret rejection text.
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.name == "unauthenticated" {
					w.WriteHeader(401)
				} else if tc.name != "save failed" {
					w.WriteHeader(503)
				}
				if tc.name == "save failed" {
					fmt.Fprint(w, `{"data":{"results":[{"id":1}]}}`)
				} else {
					fmt.Fprint(w, "portal-secret")
				}
			}))
			defer srv.Close()
			defer func() { cancel(); c.portalWG.Wait() }()
			c.portalBase = srv.URL
			if tc.name == "organization deadline" {
				c.portalClient = client
			}
			switch tc.name {
			case "browser missing":
				c.openLogin = func(context.Context, string, string) error { return errBrowserMissing }
			case "browser private error":
				c.openLogin = func(context.Context, string, string) error { return errors.New("portal-secret") }
			case "cookie private error":
				c.readCookies = func(context.Context, string) ([]cdpCookie, error) { return nil, errors.New("portal-secret") }
			case "save failed":
				if err := os.Mkdir(session, 0700); err != nil {
					t.Fatal(err)
				}
			}
			portalPost(t, h, "/provider/portal", `{"provider":"hive","key":"hive"}`, 202)
			if tc.name == "organization deadline" {
				awaitSignal(t, entered)
				close(tick)
			}
			c.portalWG.Wait()
			state := portalLoginView(t, h, "hive")
			if state.Pending || state.Error != tc.want {
				t.Fatal(state, tc.want)
			}
			if tc.name != "save failed" {
				assertFileAbsent(t, session)
			}
		})
	}
}

type portalLoginTransport func(*http.Request) (*http.Response, error)

func (f portalLoginTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func casePortalLoginKeys(t *testing.T) {
	dir, c, h, session, cancel := newPortalConsole(t)
	writeTestFile(t, filepath.Join(settingsDir(dir), "hive-auth-2.json"), `{"provider":"hive","api_key":"second-test-key"}`)
	opened := make(chan struct{}, 2)
	c.openLogin = func(ctx context.Context, _, _ string) error {
		opened <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}
	c.readCookies = func(context.Context, string) ([]cdpCookie, error) {
		t.Error("read after canceled window")
		return nil, nil
	}
	for _, key := range []string{"hive", "hive-2"} {
		portalPost(t, h, "/provider/portal", fmt.Sprintf(`{"provider":"hive","key":%q}`, key), 202)
		awaitSignal(t, opened)
	}
	for _, key := range []string{"hive", "hive-2"} {
		if state := portalLoginView(t, h, key); !state.Pending {
			t.Fatal("one account hid the other's pending state", key, state)
		}
	}
	cancel()
	c.joinPortalLogins()
	for _, key := range []string{"hive", "hive-2"} {
		if state := portalLoginView(t, h, key); state.Pending {
			t.Fatal("one account did not join", key, state)
		}
	}
	assertFileAbsent(t, session)
	second, _ := portalSessionPath(settingsDir(dir), "hive", "hive-2")
	assertFileAbsent(t, second)
}

func casePortalLoginCancel(t *testing.T) {
	_, c, h, session, cancel := newPortalConsole(t)
	opened, ended := make(chan struct{}), make(chan struct{})
	c.openLogin = func(ctx context.Context, _, _ string) error {
		close(opened)
		<-ctx.Done()
		defer close(ended)
		return ctx.Err()
	}
	c.readCookies = func(context.Context, string) ([]cdpCookie, error) {
		t.Error("read after browser cancellation")
		return nil, nil
	}
	portalPost(t, h, "/provider/portal", `{"provider":"hive","key":"hive"}`, 202)
	awaitSignal(t, opened)
	cancel()
	joined := make(chan struct{})
	go func() { c.joinPortalLogins(); close(joined) }()
	awaitSignal(t, joined)
	awaitSignal(t, ended)
	state := portalLoginView(t, h, "hive")
	if state.Pending {
		t.Fatal(state)
	}
	assertFileAbsent(t, session)
	release, err := codex.LockFile(contractContext(t), portalLockPath(session))
	if err != nil {
		t.Fatal("canceled login kept lock", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}
