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

func TestPortalLogin(t *testing.T) {
	testHome(t)
	t.Run("session and signals", casePortalLoginSaved)
	t.Run("invalid accounts", casePortalLoginInvalid)
	t.Run("foreign lock", casePortalLoginLocked)
	t.Run("fixed errors", casePortalLoginErrors)
	t.Run("cancellation joins", casePortalLoginCancel)
	t.Run("independent keys", casePortalLoginKeys)
	t.Run("Claude key", caseClaudePortalLogin)
	t.Run("Claude key organization unavailable", caseClaudePortalOrgCancel)
	t.Run("Codex session and signals", caseCodexPortalLogin)
	t.Run("Codex keeps prior session", caseCodexPortalErrors)
	t.Run("Codex cancellation joins", caseCodexPortalCancel)
}

func newPortalConsole(t *testing.T) (string, *consoleControl, http.Handler, string, context.CancelFunc) {
	// A lock another login holds is already held for the whole subtest, so its wait need not last a second.
	shortenWait(t, &portalLockWait, 100*time.Millisecond)
	dir, _, c, h := writeConsole(t)
	ctx, cancel := context.WithCancel(contractContext(t))
	c.ctx = ctx
	t.Cleanup(func() { cancel(); joinPortalConsole(t, c) })
	c.engineState = func(context.Context, string) (consoleRow, error) { return consoleRow{"state": "stopped"}, nil }
	c.wakeEngine = func(string, string) {}
	c.openLogin = func(context.Context, string, string) error { return nil }
	c.readCookies = func(context.Context, string) ([]cdpCookie, error) {
		return []cdpCookie{{Name: "hive-portal-production", Value: "portal-secret", Domain: "portal-customer-api.thehive.ai", Path: "/", Expires: -1}}, nil
	}
	path := filepath.Join(settingsDir(), "hive-auth.json")
	writeTestFile(t, path, `{"provider":"hive","api_key":"key-for-testing-only"}`)
	session, _ := portalSessionPath(filepath.Dir(path), "hive", "hive")
	return dir, c, h, session, cancel
}

func joinPortalConsole(t *testing.T, c *consoleControl) {
	t.Helper()
	done := make(chan struct{})
	go func() { c.joinWork(); close(done) }()
	awaitSignal(t, done)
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
	testHome(t)
	for _, running := range []bool{false, true} {
		t.Run(fmt.Sprint(running), func(t *testing.T) {
			dir, c, h, _, cancel := newPortalConsole(t)
			// Shared settings must own every portal asset, not the UI project's config.
			shared := settingsDir()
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
			c.wakeEngine = func(string, string) { wakes <- struct{}{} }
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
			defer cancel()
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
			awaitGroup(t, &c.workWG)
			awaitSignal(t, changes)
			awaitSignal(t, wakes)
			checkPortalSaved(t, h, session, c.now())
			root, err := engineRoot()
			designOK(t, err)
			_, quotaErr := os.Stat(runtimePath(root, "quota"))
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
	var portal codex.Portal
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
	testHome(t)
	_, c, h, session, _ := newPortalConsole(t)
	c.openLogin = func(context.Context, string, string) error { t.Error("invalid account opened browser"); return nil }
	consoleAccountFile(t, c.home, "hive", "hive-2", "", "not-an-api-key")
	consoleAccountFile(t, c.home, "claude", "claude-2", "", "subscription-account")
	for _, body := range []string{
		`{"provider":"codex","key":"codex"}`, `{"provider":"hive","key":"codex"}`,
		`{"provider":"hive","key":"../hive"}`, `{"provider":"hive","key":"hive-9"}`,
		`{"provider":"hive","key":"hive-2"}`, `{"provider":"hive","key":"hive","unknown":true}`,
		`{"provider":"claude","key":"claude-2"}`,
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
	testHome(t)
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
	testHome(t)
	for _, tc := range []struct{ name, want string }{
		{"unauthenticated", "Hive에 로그인되지 않았습니다"},
		{"rejected with cookie", "Hive 포털에 연결하지 못함"},
		{"organization deadline", "Hive 포털에 연결하지 못함"},
		{"browser missing", "Chrome 또는 Edge를 설치하세요"},
		{"browser private error", "브라우저를 띄우지 못함"},
		{"cookie private error", "브라우저를 띄우지 못함"},
		{"save failed", "포털 세션을 저장할 수 없음"},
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
			defer func() { cancel(); awaitGroup(t, &c.workWG) }()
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
			awaitGroup(t, &c.workWG)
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
	testHome(t)
	_, c, h, session, cancel := newPortalConsole(t)
	writeTestFile(t, filepath.Join(settingsDir(), "hive-auth-2.json"), `{"provider":"hive","api_key":"second-test-key"}`)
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
	joinPortalConsole(t, c)
	for _, key := range []string{"hive", "hive-2"} {
		if state := portalLoginView(t, h, key); state.Pending {
			t.Fatal("one account did not join", key, state)
		}
	}
	assertFileAbsent(t, session)
	second, _ := portalSessionPath(settingsDir(), "hive", "hive-2")
	assertFileAbsent(t, second)
}

func casePortalLoginCancel(t *testing.T) {
	testHome(t)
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
	go func() { c.joinWork(); close(joined) }()
	awaitSignal(t, joined)
	awaitSignal(t, ended)
	state := portalLoginView(t, h, "hive")
	if state.Pending {
		t.Fatal(state)
	}
	c.ctx = contractContext(t)
	c.openLogin = func(context.Context, string, string) error {
		t.Error("closed UI started portal login")
		return nil
	}
	refused := consolePost(h, "/provider/portal", `{"provider":"hive","key":"hive"}`)
	if refused.Code != 409 || !strings.Contains(refused.Body.String(), "UI가 종료 중입니다") {
		t.Fatal(refused.Code, refused.Body)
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

func newClaudePortalConsole(t *testing.T) (string, *consoleControl, http.Handler, string, context.CancelFunc) {
	dir, c, h, _, cancel := newPortalConsole(t)
	writeTestFile(t, filepath.Join(settingsDir(), "claude-auth.json"), `{"provider":"claude","api_key":"claude-test-key"}`)
	session, ok := portalSessionPath(settingsDir(), "claude", "claude")
	if !ok {
		t.Fatal("Claude key has no portal session path")
	}
	c.openLogin = func(_ context.Context, profile, address string) error {
		if profile != portalProfilePath(session) || address != "https://platform.claude.com/login" {
			t.Error("wrong Claude browser destination", profile, address)
		}
		return nil
	}
	c.readCookies = func(context.Context, string) ([]cdpCookie, error) {
		return []cdpCookie{
			{Name: "sessionKey", Value: "portal-secret", Domain: ".platform.claude.com", Path: "/", Expires: -1},
			{Name: "parent", Value: "parent-value", Domain: ".claude.com", Path: "/", Expires: -1},
			{Name: "foreign", Value: "foreign-value", Domain: ".thehive.ai", Path: "/", Expires: -1},
			{Name: "partial", Value: "partial-value", Domain: ".laude.com", Path: "/", Expires: -1},
			{Name: "host-parent", Value: "host-parent-value", Domain: "claude.com", Path: "/", Expires: -1},
		}, nil
	}
	return dir, c, h, session, cancel
}

func caseClaudePortalLogin(t *testing.T) {
	testHome(t)
	for _, status := range []int{200, 403, 404} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			dir, c, h, session, cancel := newClaudePortalConsole(t)
			calls := make(chan string, 2)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls <- r.URL.Path
				switch r.URL.Path {
				case "/models":
					if r.Header.Get("x-api-key") != "claude-test-key" || r.Header.Get("Cookie") != "" {
						t.Error("organization did not use key credentials", r.Header)
					}
					w.Header().Set("anthropic-organization-id", "key-organization")
					fmt.Fprint(w, `{}`)
				case "/api/organizations/key-organization/prepaid/credits":
					if r.Header.Get("Cookie") != "sessionKey=portal-secret; parent=parent-value" || r.Header.Get("x-api-key") != "" || r.Header.Get("Authorization") != "" {
						t.Error("wrong Console cookies or credentials", r.Header)
					}
					w.WriteHeader(status)
					fmt.Fprint(w, `{"amount":9974,"currency":"USD"}`)
				default:
					t.Error("wrong organization or endpoint", r.URL)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			defer cancel()
			if status == 200 {
				// Keep the constructor's endpoint: the transport intercepts before any external I/O.
				c.portalClient = &http.Client{Transport: portalLoginTransport(func(r *http.Request) (*http.Response, error) {
					if r.URL.Scheme != "https" || r.URL.Host != "platform.claude.com" {
						t.Error("wrong default Claude Console host", r.URL)
					}
					out := httptest.NewRecorder()
					srv.Config.Handler.ServeHTTP(out, r)
					return out.Result(), nil
				})}
			} else {
				c.portalBase = srv.URL
			}
			c.providerPreset = func(name string, auth *codex.Auth) codex.Options {
				opts := providerOptions(name, auth)
				opts.ModelsURL = srv.URL + "/models"
				return opts
			}
			portalPost(t, h, "/provider/portal", `{"provider":"claude","key":"claude"}`, 202)
			awaitGroup(t, &c.workWG)
			for _, want := range []string{"/models", "/api/organizations/key-organization/prepaid/credits"} {
				select {
				case got := <-calls:
					if got != want {
						t.Fatal("wrong login verification request", got, want)
					}
				default:
					t.Fatal("missing login verification request", want)
				}
			}
			state := portalLoginView(t, h, "claude")
			if state.Pending {
				t.Fatal("Claude login remained pending")
			}
			if status != 200 {
				if state.Error != "Claude 키 조직에 로그인되지 않았습니다" {
					t.Fatal(state)
				}
				assertFileAbsent(t, session)
				return
			}
			checkClaudePortalSaved(t, dir, h, session, state)
		})
	}
}

func checkClaudePortalSaved(t *testing.T, dir string, h http.Handler, session string, state portalLoginState) {
	if state.Error != "" {
		t.Fatal(state)
	}
	var portal codex.Portal
	if err := json.Unmarshal([]byte(readFileString(t, session)), &portal); err != nil {
		t.Fatal(err)
	}
	if portal.Org != "key-organization" || len(portal.Cookies) != 2 || portal.Cookies[0].Name != "sessionKey" || portal.Cookies[1].Name != "parent" {
		t.Fatal("wrong saved Claude organization or cookies")
	}
	assertPrivateFile(t, session)
	writeTestFile(t, filepath.Join(portalProfilePath(session), "owned"), "profile")
	portalPost(t, h, "/provider/disconnect", `{"provider":"claude","account":"claude"}`, 200)
	for _, path := range []string{filepath.Join(settingsDir(), "claude-auth.json"), session, portalProfilePath(session)} {
		assertFileAbsent(t, path)
	}
}

func newCodexPortalConsole(t *testing.T) (*consoleControl, http.Handler, string, context.CancelFunc) {
	_, c, h, _, cancel := newPortalConsole(t)
	writeTestFile(t, filepath.Join(settingsDir(), "codex-auth.json"), `{"provider":"codex","api_key":"codex-test-key"}`)
	session, ok := portalSessionPath(settingsDir(), "codex", "codex")
	if !ok {
		t.Fatal("Codex key has no portal session path")
	}
	c.openLogin = func(_ context.Context, profile, address string) error {
		if profile != portalProfilePath(session) || address != "https://platform.openai.com/settings/organization/billing/overview" {
			t.Error("wrong Codex browser destination")
		}
		return nil
	}
	c.readCookies = func(context.Context, string) ([]cdpCookie, error) {
		t.Error("Codex read cookies")
		return nil, errors.New("wrong session reader")
	}
	c.readCodexSession = func(_ context.Context, profile string) (codex.Portal, error) {
		if profile != portalProfilePath(session) {
			t.Error("wrong session profile")
		}
		return codex.Portal{Org: "key-organization", SessionKey: "portal-secret"}, nil
	}
	return c, h, session, cancel
}

func caseCodexPortalLogin(t *testing.T) {
	testHome(t)
	c, h, session, cancel := newCodexPortalConsole(t)
	c.engineState = func(context.Context, string) (consoleRow, error) { return consoleRow{"state": "running"}, nil }
	c.now = func() time.Time { return time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC) }
	wakes := make(chan struct{}, 4)
	c.wakeEngine = func(string, string) { wakes <- struct{}{} }
	changes, remove, err := c.signals.subscribeChanges(c.home, []string{"login"})
	designOK(t, err)
	defer remove()
	opened, closeWindow := make(chan struct{}), make(chan struct{})
	open := c.openLogin
	c.openLogin = func(ctx context.Context, profile, address string) error {
		if err := open(ctx, profile, address); err != nil {
			return err
		}
		close(opened)
		select {
		case <-closeWindow:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	calls := make(chan string, 2)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.URL.Path
		if r.Method != "GET" || r.Header.Get("Cookie") != "" {
			t.Error("wrong request method or mixed cookies")
		}
		switch r.URL.Path {
		case "/models":
			if r.Header.Get("Authorization") != "Bearer codex-test-key" || r.Header.Get("OpenAI-Organization") != "" {
				t.Error("key organization used portal credentials")
			}
			w.Header().Set("openai-organization", "key-organization")
			fmt.Fprint(w, `{}`)
		case "/v1/dashboard/billing/credit_grants":
			if r.URL.Host != "api.openai.com" || r.Header.Get("Authorization") != "Bearer portal-secret" || r.Header.Get("OpenAI-Organization") != "key-organization" {
				t.Error("balance used wrong endpoint or credentials")
			}
			fmt.Fprint(w, `{"total_available":166.8905086}`)
		default:
			t.Error("unexpected verification request")
			w.WriteHeader(404)
		}
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()
	defer cancel()
	c.portalClient = &http.Client{Transport: portalLoginTransport(func(r *http.Request) (*http.Response, error) {
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, r)
		return out.Result(), nil
	})}
	c.providerPreset = func(name string, auth *codex.Auth) codex.Options {
		opts := providerOptions(name, auth)
		opts.ModelsURL = srv.URL + "/models"
		return opts
	}
	writeTestFile(t, session, `{"org_id":"old","session_key":"old-session"}`)
	before := readFileString(t, session)
	portalPost(t, h, "/provider/portal", `{"provider":"codex","key":"codex"}`, 202)
	awaitSignal(t, opened)
	awaitSignal(t, changes)
	if state := portalLoginView(t, h, "codex"); !state.Pending || state.Error != "" {
		t.Fatal(state)
	}
	portalPost(t, h, "/provider/portal", `{"provider":"codex","key":"codex"}`, 409)
	portalPost(t, h, "/provider/disconnect", `{"provider":"codex","account":"codex"}`, 409)
	if readFileString(t, session) != before {
		t.Fatal("locked deletion changed session")
	}
	close(closeWindow)
	awaitGroup(t, &c.workWG)
	awaitSignal(t, changes)
	awaitSignal(t, wakes)
	checkCodexPortalSaved(t, h, session, calls)
}

func checkCodexPortalSaved(t *testing.T, h http.Handler, session string, calls <-chan string) {
	for _, want := range []string{"/models", "/v1/dashboard/billing/credit_grants"} {
		select {
		case got := <-calls:
			if got != want {
				t.Fatal("wrong verification request", got, want)
			}
		default:
			t.Fatal("missing verification request", want)
		}
	}
	if state := portalLoginView(t, h, "codex"); state.Pending || state.Error != "" {
		t.Fatal(state)
	}
	data, err := readPortalSession(settingsDir(), "codex", "codex")
	designOK(t, err)
	var portal codex.Portal
	designOK(t, json.Unmarshal(data, &portal))
	if portal.Org != "key-organization" || portal.SessionKey != "portal-secret" || len(portal.Cookies) != 0 {
		t.Fatal("wrong saved Codex session")
	}
	assertPrivateFile(t, session)
	root, err := engineRoot()
	designOK(t, err)
	if _, err := os.Stat(runtimePath(root, "quota")); err != nil {
		t.Fatal("login did not request refresh", err)
	}
	checkCodexPortalTracked(t, h)
	portalPost(t, h, "/provider/disconnect", `{"provider":"codex","account":"codex"}`, 200)
	for _, path := range []string{filepath.Join(settingsDir(), "codex-auth.json"), session, portalProfilePath(session)} {
		assertFileAbsent(t, path)
	}
}

func checkCodexPortalTracked(t *testing.T, h http.Handler) {
	found := false
	for _, row := range consoleRows(t, h, "/api/settings") {
		if row["key"] != "codex" {
			continue
		}
		found = true
		if row["portal"] != true || row["tracked"] != true {
			t.Fatal("Codex session did not become tracked", row)
		}
	}
	if !found {
		t.Fatal("Codex row missing")
	}
}

func caseCodexPortalErrors(t *testing.T) {
	testHome(t)
	for _, failure := range []string{"organization mismatch", "organization missing", "organization rejected", "session read", "balance denied", "balance unavailable", "balance format"} {
		t.Run(failure, func(t *testing.T) {
			c, h, session, cancel := newCodexPortalConsole(t)
			writeTestFile(t, session, `{"org_id":"old","session_key":"old-session"}`)
			before := readFileString(t, session)
			calls := make(chan string, 2)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls <- r.URL.Path
				if r.URL.Path == "/models" {
					switch failure {
					case "organization mismatch":
						w.Header().Set("openai-organization", "different-org")
					case "organization missing":
					case "organization rejected":
						w.WriteHeader(403)
					default:
						w.Header().Set("openai-organization", "key-organization")
					}
					return
				}
				if !strings.HasPrefix(failure, "balance") {
					t.Error("unverified organization reached balance")
				}
				switch failure {
				case "balance denied":
					w.WriteHeader(401)
				case "balance unavailable":
					w.WriteHeader(503)
				}
				fmt.Fprint(w, "portal-secret")
			}))
			defer srv.Close()
			defer cancel()
			c.portalBase = srv.URL
			c.providerPreset = func(name string, auth *codex.Auth) codex.Options {
				opts := providerOptions(name, auth)
				opts.ModelsURL = srv.URL + "/models"
				return opts
			}
			want := "Codex 포털에 연결하지 못함"
			if failure == "session read" {
				c.readCodexSession = func(context.Context, string) (codex.Portal, error) {
					return codex.Portal{}, errors.New("portal-secret")
				}
				want = "브라우저를 띄우지 못함"
			}
			portalPost(t, h, "/provider/portal", `{"provider":"codex","key":"codex"}`, 202)
			awaitGroup(t, &c.workWG)
			state := portalLoginView(t, h, "codex")
			if state.Pending || state.Error != want || readFileString(t, session) != before {
				t.Fatal("failed login changed prior session or public state", state)
			}
			wantCalls := 1
			if strings.HasPrefix(failure, "balance") {
				wantCalls = 2
			} else if failure == "session read" {
				wantCalls = 0
			}
			if len(calls) != wantCalls {
				t.Fatal("wrong verification scope", len(calls), wantCalls)
			}
		})
	}
}

func caseCodexPortalCancel(t *testing.T) {
	testHome(t)
	for _, boundary := range []string{"session", "organization", "balance"} {
		t.Run(boundary, func(t *testing.T) {
			c, h, session, cancel := newCodexPortalConsole(t)
			writeTestFile(t, session, `{"org_id":"old","session_key":"old-session"}`)
			before := readFileString(t, session)
			entered, ended := make(chan struct{}), make(chan struct{})
			if boundary == "session" {
				c.readCodexSession = func(ctx context.Context, _ string) (codex.Portal, error) {
					close(entered)
					defer close(ended)
					<-ctx.Done()
					return codex.Portal{}, ctx.Err()
				}
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/models" && boundary != "organization" {
					w.Header().Set("openai-organization", "key-organization")
					return
				}
				close(entered)
				defer close(ended)
				<-r.Context().Done()
			}))
			defer srv.Close()
			defer cancel()
			c.portalBase = srv.URL
			c.providerPreset = func(name string, auth *codex.Auth) codex.Options {
				opts := providerOptions(name, auth)
				opts.ModelsURL = srv.URL + "/models"
				return opts
			}
			portalPost(t, h, "/provider/portal", `{"provider":"codex","key":"codex"}`, 202)
			awaitSignal(t, entered)
			cancel()
			joinPortalConsole(t, c)
			awaitSignal(t, ended)
			if state := portalLoginView(t, h, "codex"); state.Pending || state.Error == "" || readFileString(t, session) != before {
				t.Fatal("canceled login did not preserve prior session", state)
			}
			release, err := codex.LockFile(contractContext(t), portalLockPath(session))
			designOK(t, err)
			designOK(t, release())
			c.ctx = contractContext(t)
			out := consolePost(h, "/provider/portal", `{"provider":"codex","key":"codex"}`)
			if out.Code != 409 || !strings.Contains(out.Body.String(), "UI가 종료 중입니다") {
				t.Fatal("closed UI admitted login", out.Code, out.Body)
			}
		})
	}
}

func caseClaudePortalOrgCancel(t *testing.T) {
	testHome(t)
	_, c, h, session, cancel := newClaudePortalConsole(t)
	entered := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
	}))
	defer srv.Close()
	defer cancel()
	c.providerPreset = func(name string, auth *codex.Auth) codex.Options {
		opts := providerOptions(name, auth)
		opts.ModelsURL = srv.URL + "/models"
		return opts
	}
	portalPost(t, h, "/provider/portal", `{"provider":"claude","key":"claude"}`, 202)
	awaitSignal(t, entered)
	if state := portalLoginView(t, h, "claude"); !state.Pending {
		t.Fatal("unanswered organization request did not remain pending", state)
	}
	cancel()
	awaitGroup(t, &c.workWG)
	state := portalLoginView(t, h, "claude")
	if state.Pending || state.Error == "" {
		t.Fatal("canceled organization request did not end login", state)
	}
	assertFileAbsent(t, session)
	c.ctx = contractContext(t)
	c.openLogin = func(context.Context, string, string) error { return errBrowserMissing }
	portalPost(t, h, "/provider/portal", `{"provider":"claude","key":"claude"}`, 202)
	awaitGroup(t, &c.workWG)
	if state := portalLoginView(t, h, "claude"); state.Pending || state.Error != errBrowserMissing.Error() {
		t.Fatal("canceled login retained its pending state or portal lock", state)
	}
}
