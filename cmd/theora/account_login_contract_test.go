package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func caseAccountLoginFailureCleanup(t *testing.T) {
	testHome(t)
	for _, test := range []struct {
		name string
		run  func(context.Context, string) error
	}{
		{"provider error", func(_ context.Context, path string) error {
			if err := os.WriteFile(path, []byte("partial"), 0600); err != nil {
				return err
			}
			return errors.New("provider denied")
		}},
		{"invalid auth", func(_ context.Context, path string) error { return os.WriteFile(path, []byte("not-json"), 0600) }},
		{"missing auth", func(context.Context, string) error { return nil }},
		{"wrong provider", loginWriter("xai", "wrong", "")},
	} {
		t.Run(test.name, func(t *testing.T) {
			project, dir := accountProject(t)
			writeStoredAuth(t, dir, "codex-auth.json", "codex", "one", "")
			writeOrder(t, dir, `{"codex":["codex"]}`)
			before := directorySnapshot(t, dir)
			if err := addAccount(context.Background(), "codex", project, test.run); err == nil {
				t.Fatal("failed login accepted")
			}
			assertSnapshot(t, dir, before)
			assertNoLoginTemp(t, dir)
		})
	}
	t.Run("number exhausted", checkAccountNumberExhausted)
	t.Run("marker failure", checkAccountMarkerFailure)
	t.Run("order write failure", checkAccountOrderWriteFailure)
}

func caseLoginAddsNextAccount(t *testing.T) {
	testHome(t)
	t.Run("append", checkLoginAppend)
	t.Run("relogin", checkAccountRelogin)
	t.Run("relogin refresh lock", checkReloginRefreshLock)
	t.Run("relogin HTTP sequence", checkReloginHTTPSequence)
	t.Run("duplicate account id", func(t *testing.T) { checkDuplicateLogin(t, "same-id", "other@example.com") })
	t.Run("duplicate email", func(t *testing.T) { checkDuplicateLogin(t, "different-id", "one@example.com") })
	t.Run("JWT email", checkDuplicateJWTLogin)
	t.Run("deleted maximum", checkDeletedAccountNumber)
	t.Run("marker collision", checkAccountMarkerCollision)
	t.Run("other provider", checkLoginOtherProvider)
}

func caseLogoutAccountRemovesFileAndOrder(t *testing.T) {
	testHome(t)
	project, dir := accountProject(t)
	configProject(t, project)
	writeStoredAuth(t, dir, "codex-auth.json", "codex", "one", "")
	claude := writeStoredAuth(t, dir, "claude-auth.json", "claude", "claude", "")
	xai := writeStoredAuth(t, dir, "xai-auth-2.json", "xai", "xai", "")
	writeOrder(t, dir, `{"codex":["codex"],"claude":["claude"],"xai":["xai-2"]}`)
	assertFileAbsent(t, filepath.Join(dir, "codex-auth.used"))
	if code, _, stderr := invoke(t, project, "logout"); code != 0 || stderr != "" {
		t.Fatalf("logout: %d %s", code, stderr)
	}
	assertFileAbsent(t, filepath.Join(dir, "codex-auth.json"))
	assertPrivateFile(t, filepath.Join(dir, "codex-auth.used"))
	doc := storedAccountOrder(t, dir)
	if len(doc["codex"]) != 0 {
		t.Fatalf("deleted key still saved: %v", doc)
	}
	assertStoredOrder(t, doc, "claude", []string{"claude"})
	assertStoredOrder(t, doc, "xai", []string{"xai-2"})
	if err := addAccount(context.Background(), "codex", project, loginWriter("codex", "two", "")); err != nil {
		t.Fatal(err)
	}
	assertStoredIdentity(t, dir, "codex-auth-2.json", "two")
	assertFileAbsent(t, filepath.Join(dir, "codex-auth.json"))
	assertPrivateFile(t, filepath.Join(dir, "codex-auth.used"))
	doc = storedAccountOrder(t, dir)
	assertStoredOrder(t, doc, "codex", []string{"codex-2"})
	assertStoredOrder(t, doc, "claude", []string{"claude"})
	assertStoredOrder(t, doc, "xai", []string{"xai-2"})
	if readFileString(t, filepath.Join(dir, "claude-auth.json")) != claude || readFileString(t, filepath.Join(dir, "xai-auth-2.json")) != xai {
		t.Fatal("other account changed")
	}
	t.Run("named account", checkLogoutNamedAccount)
}

func accountProject(t *testing.T) (string, string) {
	testHome(t)
	project := t.TempDir()
	dir := secretsDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return project, dir
}

func assertFileAbsent(t *testing.T, path string) {
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("unexpected file %s: %v", path, err)
	}
}

func assertNoLoginTemp(t *testing.T, dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "login-") || strings.HasPrefix(entry.Name(), ".fileio-") {
			t.Fatalf("temporary file remains: %s", entry.Name())
		}
	}
}

func assertPrivateFile(t *testing.T, path string) {
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if perm := info.Mode().Perm(); perm != 0600 && perm != 0666 {
		t.Fatalf("%s permissions %o", path, perm)
	}
}

func assertSnapshot(t *testing.T, dir string, before map[string]string) {
	if !reflect.DeepEqual(before, directorySnapshot(t, dir)) {
		t.Fatal("files changed after rejection")
	}
}

func assertStoredIdentity(t *testing.T, dir, name, id string) {
	auth, err := codex.LoadAuth(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if auth.AccountID != id {
		t.Fatalf("saved account id %q, want %q", auth.AccountID, id)
	}
}

func assertStoredOrder(t *testing.T, doc accountOrderDoc, provider string, want []string) {
	if !reflect.DeepEqual(doc[provider], want) {
		t.Fatalf("saved %s order %v, want %v", provider, doc[provider], want)
	}
}

func checkAccountMarkerCollision(t *testing.T) {
	testHome(t)
	project, dir := accountProject(t)
	kept := writeStoredAuth(t, dir, "codex-auth.json", "codex", "one", "")
	var tried []int
	err := addAccountCreate(context.Background(), "codex", project, loginWriter("codex", "three", ""), func(dir, provider string, n int) error {
		tried = append(tried, n)
		if len(tried) == 1 {
			if err := os.WriteFile(filepath.Join(dir, accountFileName(provider, n, ".used")), []byte("claimed"), 0600); err != nil {
				return err
			}
		}
		return createMarker(dir, provider, n)
	})
	if err != nil || !reflect.DeepEqual(tried, []int{2, 3}) {
		t.Fatalf("marker attempts %v: %v", tried, err)
	}
	if readFileString(t, filepath.Join(dir, "codex-auth-2.used")) != "claimed" || readFileString(t, filepath.Join(dir, "codex-auth.json")) != kept {
		t.Fatal("collision overwrote existing file")
	}
	assertFileAbsent(t, filepath.Join(dir, "codex-auth-2.json"))
	assertStoredIdentity(t, dir, "codex-auth-3.json", "three")
	assertPrivateFile(t, filepath.Join(dir, "codex-auth-3.used"))
	assertStoredOrder(t, storedAccountOrder(t, dir), "codex", []string{"codex", "codex-3"})
}

func checkAccountMarkerFailure(t *testing.T) {
	testHome(t)
	project, dir := accountProject(t)
	writeStoredAuth(t, dir, "codex-auth.json", "codex", "one", "")
	before := directorySnapshot(t, dir)
	denied := errors.New("marker denied")
	err := addAccountCreate(context.Background(), "codex", project, loginWriter("codex", "two", ""), func(string, string, int) error { return denied })
	if !errors.Is(err, denied) {
		t.Fatal(err)
	}
	assertSnapshot(t, dir, before)
}

func checkAccountNumberExhausted(t *testing.T) {
	testHome(t)
	project, dir := accountProject(t)
	writeStoredAuth(t, dir, "codex-auth.json", "codex", "one", "")
	writeTestFile(t, filepath.Join(dir, accountFileName("codex", math.MaxInt, ".used")), "kept")
	before := directorySnapshot(t, dir)
	err := addAccount(context.Background(), "codex", project, loginWriter("codex", "two", ""))
	if !errors.Is(err, errAccountNumberExhausted) {
		t.Fatal(err)
	}
	assertSnapshot(t, dir, before)
}

func checkAccountOrderWriteFailure(t *testing.T) {
	testHome(t)
	project, dir := accountProject(t)
	kept := writeStoredAuth(t, dir, "codex-auth.json", "codex", "one", "")
	err := addAccountCreate(context.Background(), "codex", project, loginWriter("codex", "two", ""), func(dir, provider string, n int) error {
		if err := os.Mkdir(filepath.Join(dir, "accounts.json"), 0700); err != nil {
			return err
		}
		return createMarker(dir, provider, n)
	})
	if err == nil {
		t.Fatal("order write failure accepted")
	}
	assertFileAbsent(t, filepath.Join(dir, "codex-auth-2.json"))
	assertPrivateFile(t, filepath.Join(dir, "codex-auth-2.used"))
	assertNoLoginTemp(t, dir)
	if readFileString(t, filepath.Join(dir, "codex-auth.json")) != kept {
		t.Fatal("existing account changed")
	}
}

func checkDeletedAccountNumber(t *testing.T) {
	testHome(t)
	project, dir := accountProject(t)
	kept := writeStoredAuth(t, dir, "codex-auth.json", "codex", "one", "")
	writeStoredAuth(t, dir, "codex-auth-10000.json", "codex", "high", "")
	writeOrder(t, dir, `{"codex":["codex","codex-10000"]}`)
	if err := logoutAccount(project, "codex", "codex-10000"); err != nil {
		t.Fatal(err)
	}
	assertStoredOrder(t, storedAccountOrder(t, dir), "codex", []string{"codex"})
	if err := addAccount(context.Background(), "codex", project, loginWriter("codex", "next", "")); err != nil {
		t.Fatal(err)
	}
	assertFileAbsent(t, filepath.Join(dir, "codex-auth-10000.json"))
	assertPrivateFile(t, filepath.Join(dir, "codex-auth-10000.used"))
	assertPrivateFile(t, filepath.Join(dir, "codex-auth-10001.used"))
	assertStoredIdentity(t, dir, "codex-auth-10001.json", "next")
	assertStoredOrder(t, storedAccountOrder(t, dir), "codex", []string{"codex", "codex-10001"})
	if readFileString(t, filepath.Join(dir, "codex-auth.json")) != kept {
		t.Fatal("remaining account changed")
	}
}

func checkDuplicateJWTLogin(t *testing.T) {
	testHome(t)
	project, dir := accountProject(t)
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"jwt@example.com"}`))
	body := fmt.Sprintf(`{"access_token":"secret","refresh_token":"refresh","account_id":"one","id_token":"hdr.%s.sig","expires_at":"2099-01-01T00:00:00Z"}`, payload)
	writeTestFile(t, filepath.Join(dir, "codex-auth.json"), body)
	before := directorySnapshot(t, dir)
	err := addAccount(context.Background(), "codex", project, loginWriter("codex", "two", "jwt@example.com"))
	if err == nil || !strings.Contains(err.Error(), "account_already_registered: jwt@example.com") {
		t.Fatal(err)
	}
	assertSnapshot(t, dir, before)
}

func checkDuplicateLogin(t *testing.T, id, email string) {
	project, dir := accountProject(t)
	writeStoredAuth(t, dir, "codex-auth.json", "codex", "same-id", "one@example.com")
	writeOrder(t, dir, `{"codex":["codex"]}`)
	before := directorySnapshot(t, dir)
	err := addAccount(context.Background(), "codex", project, loginWriter("codex", id, email))
	if err == nil || !strings.Contains(err.Error(), "account_already_registered: one@example.com") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("duplicate error: %v", err)
	}
	assertSnapshot(t, dir, before)
	assertNoLoginTemp(t, dir)
}

func checkLoginAppend(t *testing.T) {
	testHome(t)
	project, dir := accountProject(t)
	kept := writeStoredAuth(t, dir, "codex-auth.json", "codex", "one", "one@example.com")
	writeStoredAuth(t, dir, "codex-auth-3.json", "codex", "three", "three@example.com")
	other := writeStoredAuth(t, dir, "claude-auth.json", "claude", "claude", "claude@example.com")
	writeOrder(t, dir, `{"codex":["codex-3","codex"],"claude":["claude"]}`)
	if err := addAccount(context.Background(), "codex", project, loginWriter("codex", "four", "four@example.com")); err != nil {
		t.Fatal(err)
	}
	assertStoredIdentity(t, dir, "codex-auth-4.json", "four")
	assertFileAbsent(t, filepath.Join(dir, "codex-auth-2.json"))
	for _, name := range []string{"codex-auth-4.json", "codex-auth-4.used", "accounts.json"} {
		assertPrivateFile(t, filepath.Join(dir, name))
	}
	if readFileString(t, filepath.Join(dir, "codex-auth.json")) != kept || readFileString(t, filepath.Join(dir, "claude-auth.json")) != other {
		t.Fatal("existing account changed")
	}

	doc := storedAccountOrder(t, dir)
	assertStoredOrder(t, doc, "codex", []string{"codex-3", "codex", "codex-4"})
	assertStoredOrder(t, doc, "claude", []string{"claude"})
	assertNoLoginTemp(t, dir)
}

func checkLoginOtherProvider(t *testing.T) {
	testHome(t)
	project, dir := accountProject(t)
	kept := writeStoredAuth(t, dir, "claude-auth.json", "claude", "same", "same@example.com")
	if err := addAccount(context.Background(), "codex", project, loginWriter("codex", "same", "same@example.com")); err != nil {
		t.Fatal(err)
	}
	assertStoredIdentity(t, dir, "codex-auth.json", "same")
	if readFileString(t, filepath.Join(dir, "claude-auth.json")) != kept {
		t.Fatal("other provider changed")
	}
}

func checkLogoutNamedAccount(t *testing.T) {
	testHome(t)
	project, dir := accountProject(t)
	configProject(t, project)
	kept := writeStoredAuth(t, dir, "codex-auth.json", "codex", "one", "")
	writeStoredAuth(t, dir, "codex-auth-2.json", "codex", "two", "")
	writeOrder(t, dir, `{"codex":["codex-2","codex"],"claude":["claude"]}`)
	if code, _, stderr := invoke(t, project, "logout", "--account", "codex-2"); code != 0 || stderr != "" {
		t.Fatalf("named logout: %d %s", code, stderr)
	}
	assertFileAbsent(t, filepath.Join(dir, "codex-auth-2.json"))
	assertPrivateFile(t, filepath.Join(dir, "codex-auth-2.used"))
	doc := storedAccountOrder(t, dir)
	assertStoredOrder(t, doc, "codex", []string{"codex"})
	assertStoredOrder(t, doc, "claude", []string{"claude"})
	if readFileString(t, filepath.Join(dir, "codex-auth.json")) != kept {
		t.Fatal("default account changed")
	}
}

func directorySnapshot(t *testing.T, dir string) map[string]string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	snap := make(map[string]string)
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		snap[entry.Name()] = readFileString(t, path) + fmt.Sprintf("#%o", info.Mode().Perm())
	}
	return snap
}

func loginWriter(provider, id, email string) func(context.Context, string) error {
	return func(_ context.Context, path string) error {
		return os.WriteFile(path, []byte(storedAuthBody(provider, id, email)), 0600)
	}
}

func readFileString(t *testing.T, path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func storedAccountOrder(t *testing.T, dir string) accountOrderDoc {
	doc, err := parseAccountOrder([]byte(readFileString(t, filepath.Join(dir, "accounts.json"))))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func storedAuthBody(provider, id, email string) string {
	return fmt.Sprintf(`{"provider":%q,"access_token":"secret","refresh_token":"refresh","account_id":%q,"email":%q,"user_agent":"claude-cli/2.1.292 (external, cli)","expires_at":"2099-01-01T00:00:00Z"}`, provider, id, email)
}

func writeStoredAuth(t *testing.T, dir, name, provider, id, email string) string {
	body := storedAuthBody(provider, id, email)
	writeTestFile(t, filepath.Join(dir, name), body)
	return body
}

func checkAccountRelogin(t *testing.T) {
	project, dir := accountProject(t)
	writeStoredAuth(t, dir, "codex-auth.json", "codex", "one", "one@example.com")
	other := writeStoredAuth(t, dir, "codex-auth-3.json", "codex", "three", "three@example.com")
	writeOrder(t, dir, `{"codex":["codex-3","codex"]}`)
	writeTestFile(t, filepath.Join(dir, "credits.json"), `{"codex":true}`)
	order := readFileString(t, filepath.Join(dir, "accounts.json"))
	next, err := nextAccountNumber(dir, "codex")
	designOK(t, err)
	login := func(ctx context.Context, path string) error {
		return os.WriteFile(path, []byte(strings.Replace(storedAuthBody("codex", "one", "one@example.com"), `"refresh"`, `"new-refresh"`, 1)), 0600)
	}
	designOK(t, authenticate(t.Context(), "login", "codex", "codex", project, io.Discard, login))
	auth, err := codex.LoadAuth(filepath.Join(dir, "codex-auth.json"))
	if err != nil || auth.RefreshToken != "new-refresh" || auth.AccountID != "one" {
		t.Fatal("relogin did not replace same key", err)
	}
	gotNext, err := nextAccountNumber(dir, "codex")
	if err != nil || gotNext != next || readFileString(t, filepath.Join(dir, "accounts.json")) != order || readFileString(t, filepath.Join(dir, "credits.json")) != `{"codex":true}` || readFileString(t, filepath.Join(dir, "codex-auth-3.json")) != other {
		t.Fatal("relogin changed numbering, order, credits, or another account", err)
	}
	err = authenticate(t.Context(), "login", "codex", "codex", project, io.Discard, loginWriter("codex", "three", "three@example.com"))
	if err == nil || !strings.Contains(err.Error(), "account_already_registered") {
		t.Fatal("other key duplicate accepted", err)
	}
	assertNoLoginTemp(t, dir)
}

func checkReloginRefreshLock(t *testing.T) {
	project, dir := accountProject(t)
	provider := "claude"
	path := filepath.Join(dir, "claude-auth.json")
	writeStoredAuth(t, dir, "claude-auth.json", provider, "one", "")
	auth, err := codex.LoadAuth(path)
	designOK(t, err)
	entered, finish := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-finish
		fmt.Fprint(w, `{"access_token":"refreshed","refresh_token":"rotated","expires_in":3600}`)
	}))
	defer srv.Close()
	refreshDone := make(chan error, 1)
	go func() {
		refreshDone <- auth.Refresh(t.Context(), codex.NewClient(auth, codex.Options{TokenURL: srv.URL}))
	}()
	awaitSignal(t, entered)
	// Refresh has read the old file and owns the same lock as publication.
	ctx, cancel := context.WithCancel(t.Context())
	err = authenticate(ctx, "login", provider, provider, project, io.Discard, func(ctx context.Context, temp string) error {
		if err := loginWriter(provider, "cancelled", "")(ctx, temp); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Error("relogin publication ignored auth lock cancellation", err)
	}
	staged := make(chan struct{})
	loginDone := make(chan error, 1)
	go func() {
		loginDone <- authenticate(t.Context(), "login", provider, provider, project, io.Discard, func(ctx context.Context, temp string) error {
			err := loginWriter(provider, "relogged", "")(ctx, temp)
			close(staged)
			return err
		})
	}()
	awaitSignal(t, staged)
	close(finish)
	designOK(t, awaitSignal(t, refreshDone))
	designOK(t, awaitSignal(t, loginDone))
	assertStoredIdentity(t, dir, "claude-auth.json", "relogged")
	// A stale UA writer must reload the newly published credentials under its lock.
	designOK(t, auth.SetUserAgent(t.Context(), codex.CLIUserAgent(provider, "9.9.9")))
	assertStoredIdentity(t, dir, "claude-auth.json", "relogged")
}

func checkReloginHTTPSequence(t *testing.T) {
	_, _, c, h := writeConsole(t)
	c.wakeEngine = func(string, string) {}
	writeStoredAuth(t, secretsDir(), "codex-auth.json", "codex", "one", "")
	writeTestFile(t, filepath.Join(secretsDir(), "codex-auth-2.json"), `{"provider":"codex","api_key":"fixture-key"}`)
	for _, key := range []string{"missing", "claude", "codex-2", "../codex"} {
		out := consolePost(h, "/provider/connect", string(mustJSON(t, consoleRow{"provider": "codex", "account": key})))
		if out.Code != 400 {
			t.Fatal("invalid relogin account accepted", key, out.Code, out.Body)
		}
	}
	for i, failure := range []bool{false, true} {
		finish := make(chan struct{})
		c.loginRun = func(ctx context.Context, provider, account, project string, out io.Writer) error {
			if provider != "codex" || account != "codex" || project != c.home {
				return errors.New("login identity was not forwarded")
			}
			return authenticate(ctx, "login", provider, account, project, out, func(ctx context.Context, temp string) error {
				fmt.Fprintln(out, "https://login.invalid/")
				select {
				case <-finish:
				case <-ctx.Done():
					return ctx.Err()
				}
				if failure {
					return errors.New("login denied")
				}
				return loginWriter(provider, "relogged", "")(ctx, temp)
			})
		}
		out := consolePost(h, "/provider/connect", `{"provider":"codex","account":"codex"}`)
		var response map[string]any
		designOK(t, json.Unmarshal(out.Body.Bytes(), &response))
		seq := float64(i + 1)
		if out.Code != 200 || response["seq"] != seq {
			t.Fatal("missing increasing login sequence", out.Code, response)
		}
		checkLoginSnapshot(t, h, seq, true, false)
		close(finish)
		c.workWG.Wait()
		checkLoginSnapshot(t, h, seq, false, failure)
		assertStoredIdentity(t, secretsDir(), "codex-auth.json", "relogged")
	}
}

func checkLoginSnapshot(t *testing.T, h http.Handler, seq float64, active, failure bool) {
	t.Helper()
	var value struct {
		Login struct {
			Seq    float64 `json:"seq"`
			Active bool    `json:"active"`
		} `json:"login"`
		Error *consoleLoginError `json:"login_error"`
	}
	designOK(t, json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &value))
	if value.Login.Seq != seq || value.Login.Active != active || (value.Error != nil) != failure {
		t.Fatal("login snapshot does not describe execution", value)
	}
}

func caseCoralKey(t *testing.T) {
	testHome(t)
	const key = "cb_123456789012345678901234"
	for _, tc := range []struct {
		name           string
		upstream, want int
		extra          string
	}{
		{"accepted", 200, 200, ""}, {"unauthorized", 401, 400, ""}, {"forbidden", 403, 400, ""}, {"upstream", 500, 502, ""},
		{"workspace", 200, 400, `,"workspace_id":"wrkspc_test"`}, {"empty workspace", 200, 400, `,"workspace_id":""`}, {"null workspace", 200, 400, `,"workspace_id":null`},
		{"redirect", 302, 502, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, _, c, h := writeConsole(t)
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != "GET" || r.URL.Path != "/v1/models" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer "+key) || r.Header.Get("x-api-key") != "" || r.Header.Get("anthropic-workspace-id") != "" {
					t.Error("bad key verification request", r.Method, r.URL.Path)
				}
				w.Header().Set("Location", "/redirected")
				w.WriteHeader(tc.upstream)
				fmt.Fprint(w, `{"error":{"message":"`+key+`"}}`)
			}))
			defer srv.Close()
			c.providerPreset = func(name string, auth *codex.Auth) codex.Options {
				opts := providerOptions(name, auth)
				opts.ModelsURL = srv.URL + "/v1/models"
				return opts
			}
			body := fmt.Sprintf(`{"provider":"coral","key":%q%s}`, key, tc.extra)
			r := consolePost(h, "/provider/key", body)
			if r.Code != tc.want || strings.Contains(r.Body.String(), key) {
				t.Fatal(r.Code, r.Body)
			}
			dir := secretsDir()
			if tc.want != 200 {
				if len(accountFiles(dir, "coral")) != 0 {
					t.Fatal("rejected key saved")
				}
				if tc.extra != "" && calls != 0 {
					t.Fatal("workspace reached provider")
				}
				return
			}
			if calls != 1 {
				t.Fatal("redirect followed", calls)
			}
			checkCoralKeySaved(t, h, project, body, key)
		})
	}
	_, _, _, h := writeConsole(t)
	for _, key := range []string{"short", strings.Repeat("k", 513), strings.Repeat("k", 20) + " x"} {
		if r := consolePost(h, "/provider/key", fmt.Sprintf(`{"provider":"coral","key":%q}`, key)); r.Code != 400 {
			t.Fatal(r.Code, r.Body)
		}
	}
}

func checkCoralKeySaved(t *testing.T, h http.Handler, project, body, key string) {
	dir := secretsDir()
	path := authPath("coral")
	assertPrivateFile(t, path)
	auth, err := codex.LoadAuth(path)
	if err != nil || auth.Provider != "coral" || auth.APIKey != key {
		t.Fatal("bad saved Coral auth", err)
	}
	assertStoredOrder(t, storedAccountOrder(t, dir), "coral", []string{"coral"})
	before := directorySnapshot(t, dir)
	if r := consolePost(h, "/provider/key", body); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	assertSnapshot(t, dir, before)
	second := strings.Replace(body, key, key+"2", 1)
	if r := consolePost(h, "/provider/key", second); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	assertStoredOrder(t, storedAccountOrder(t, dir), "coral", []string{"coral", "coral-2"})
	rows := consoleRows(t, h, "/api/settings")
	if len(rows) != 2 || rows[0]["provider"] != "coral" || rows[0]["kind"] != "api_key" || rows[0]["name"] != "API 키 …1234" {
		t.Fatal(rows)
	}
}

func caseProviderRegistration(t *testing.T) {
	testHome(t)
	ids := make([]string, 0, len(codex.Providers))
	for _, p := range codex.Providers {
		ids = append(ids, p.ID)
		if slices.Contains(config.CLIProviders, p.ID) {
			t.Fatal("CLI provider registered for login", p.ID)
		}
		if providerPresets[p.ID] == nil {
			t.Fatal("missing preset", p.ID)
		}
	}
	ids = append(ids, config.CLIProviders...)
	if !reflect.DeepEqual(ids, config.Providers) {
		t.Fatal(ids, config.Providers)
	}
	if _, err := parseArguments([]string{"login", "--provider", "coral"}, t.TempDir()); err == nil {
		t.Fatal("key-only CLI login accepted")
	}
	t.Run("added Responses key provider", caseAddedProvider)
}

func caseAddedProvider(t *testing.T) {
	testHome(t)
	before := codex.Providers
	codex.Providers = append(append([]codex.Provider{}, before...), codex.Provider{ID: "orca", Name: "Orca", Key: true, KeyOnly: true})
	t.Cleanup(func() { codex.Providers = before; delete(providerPresets, "orca") })
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/responses" || r.Header.Get("Authorization") != "Bearer orca-test-key-123456789" || r.Header.Get("x-api-key") != "" {
			t.Error("wrong registered request", r.Method, r.URL.Path, r.Header)
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	providerPresets["orca"] = func(*codex.Auth) codex.Options {
		opts := codex.CoralOptions()
		opts.URL = srv.URL + "/responses"
		return opts
	}
	project, dir := accountProject(t)
	writeTestFile(t, filepath.Join(dir, "orca-auth.json"), `{"provider":"orca","api_key":"orca-test-key-123456789"}`)
	p := newFileProvider(project, nil)
	if p.files["orca"] == nil {
		t.Fatal("registered auth file not discovered")
	}
	client, key, err := p.selectedClient(t.Context(), "orca")
	if err != nil || key != "orca" {
		t.Fatal(key, err)
	}
	result, err := client.Complete(t.Context(), codex.Request{Model: "fixture", Items: []codex.Item{{Kind: "message", Role: "user", Text: "hello"}}})
	if err != nil || result.Status != "completed" || calls != 1 {
		t.Fatal(result, err, calls)
	}
}
