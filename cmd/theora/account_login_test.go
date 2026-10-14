package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestLoginAddsNextAccount(t *testing.T) {
	t.Parallel()
	t.Run("append", checkLoginAppend)
	t.Run("duplicate account id", func(t *testing.T) { checkDuplicateLogin(t, "same-id", "other@example.com") })
	t.Run("duplicate email", func(t *testing.T) { checkDuplicateLogin(t, "different-id", "one@example.com") })
	t.Run("JWT email", checkDuplicateJWTLogin)
	t.Run("deleted maximum", checkDeletedAccountNumber)
	t.Run("marker collision", checkAccountMarkerCollision)
	t.Run("other provider", checkLoginOtherProvider)
}

func checkLoginAppend(t *testing.T) {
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
	// Check persisted keys, not the read projection that fills missing keys.
	doc := storedAccountOrder(t, dir)
	assertStoredOrder(t, doc, "codex", []string{"codex-3", "codex", "codex-4"})
	assertStoredOrder(t, doc, "claude", []string{"claude"})
	assertNoLoginTemp(t, dir)
	checkLoginSecondFile(t)
}

func checkLoginSecondFile(t *testing.T) {
	project, dir := accountProject(t)
	writeStoredAuth(t, dir, "codex-auth.json", "codex", "one", "")
	if err := addAccount(context.Background(), "codex", project, loginWriter("codex", "two", "")); err != nil {
		t.Fatal(err)
	}
	assertStoredIdentity(t, dir, "codex-auth-2.json", "two")
	assertPrivateFile(t, filepath.Join(dir, "codex-auth-2.used"))
	assertStoredOrder(t, storedAccountOrder(t, dir), "codex", []string{"codex", "codex-2"})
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

func checkDuplicateJWTLogin(t *testing.T) {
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

func checkDeletedAccountNumber(t *testing.T) {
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

func checkAccountMarkerCollision(t *testing.T) {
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

func checkLoginOtherProvider(t *testing.T) {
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

func TestLogoutAccountRemovesFileAndOrder(t *testing.T) {
	t.Parallel()
	project, dir := accountProject(t)
	if code, _, stderr := invoke(t, project, "project", "add", project); code != 0 {
		t.Fatal(stderr)
	}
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

func checkLogoutNamedAccount(t *testing.T) {
	project, dir := accountProject(t)
	if code, _, stderr := invoke(t, project, "project", "add", project); code != 0 {
		t.Fatal(stderr)
	}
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

func TestAccountLoginFailureCleanup(t *testing.T) {
	t.Parallel()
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

func checkAccountNumberExhausted(t *testing.T) {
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

func checkAccountMarkerFailure(t *testing.T) {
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

func checkAccountOrderWriteFailure(t *testing.T) {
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

func TestLogoutRejectsInvalidAccount(t *testing.T) {
	t.Parallel()
	project, dir := accountProject(t)
	if code, _, stderr := invoke(t, project, "project", "add", project); code != 0 {
		t.Fatal(stderr)
	}
	writeStoredAuth(t, dir, "codex-auth.json", "codex", "one", "")
	writeStoredAuth(t, dir, "claude-auth.json", "claude", "claude", "")
	writeOrder(t, dir, `{"codex":["codex"],"claude":["claude"]}`)
	before := directorySnapshot(t, dir)
	for _, args := range [][]string{
		{"logout", "--provider", "codex", "--account", "claude"},
		{"logout", "--provider", "codex", "--account", "claude-2"},
		{"logout", "--provider", "xai", "--account", "codex"},
		{"logout", "--account", "nope"}, {"logout", "--account", "codex-2"},
		{"logout", "--account", "codex-02"}, {"logout", "--account", "codex-1"},
		{"logout", "--account", "../codex"},
	} {
		if code, _, stderr := invoke(t, project, args...); code == 0 || !strings.Contains(stderr, "invalid account") {
			t.Fatalf("%q: %d %s", args, code, stderr)
		}
		assertSnapshot(t, dir, before)
	}
	if code, _, stderr := invoke(t, project, "login", "--account", "codex"); code != 2 || !strings.Contains(stderr, "--account is not valid for login") {
		t.Fatalf("login --account: %d %s", code, stderr)
	}
	assertSnapshot(t, dir, before)
}

func accountProject(t *testing.T) (string, string) {
	project := t.TempDir()
	dir := filepath.Join(project, ".theora", "config")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return project, dir
}

func storedAuthBody(provider, id, email string) string {
	return fmt.Sprintf(`{"provider":%q,"access_token":"secret","refresh_token":"refresh","account_id":%q,"email":%q,"user_agent":"claude-cli/2.1.292 (external, cli)","expires_at":"2099-01-01T00:00:00Z"}`, provider, id, email)
}

func writeStoredAuth(t *testing.T, dir, name, provider, id, email string) string {
	body := storedAuthBody(provider, id, email)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return body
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

func assertStoredOrder(t *testing.T, doc accountOrderDoc, provider string, want []string) {
	if !reflect.DeepEqual(doc[provider], want) {
		t.Fatalf("saved %s order %v, want %v", provider, doc[provider], want)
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

func assertPrivateFile(t *testing.T, path string) {
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows reports writable files as 0666, without POSIX group/other bits.
	if perm := info.Mode().Perm(); perm != 0600 && perm != 0666 {
		t.Fatalf("%s permissions %o", path, perm)
	}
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
		if strings.HasPrefix(entry.Name(), "login-") || strings.HasPrefix(entry.Name(), ".acct-") {
			t.Fatalf("temporary file remains: %s", entry.Name())
		}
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

func assertSnapshot(t *testing.T, dir string, before map[string]string) {
	if !reflect.DeepEqual(before, directorySnapshot(t, dir)) {
		t.Fatal("files changed after rejection")
	}
}
