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
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
)

func TestConsoleProviderKey(t *testing.T) {
	t.Parallel()
	project, s, c, h := writeConsole(t)
	var status atomic.Int32
	var hits atomic.Int32
	status.Store(200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/v1/models" || r.URL.RawQuery != "limit=1" || r.Method != "GET" || r.Header.Get("x-api-key") != testClaudeKey || r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("Authorization") != "" {
			t.Error("wrong key verification", r.URL, r.Header)
		}
		if status.Load() == 302 {
			w.Header().Set("Location", "/redirect")
		}
		w.WriteHeader(int(status.Load()))
		fmt.Fprint(w, testClaudeKey)
	}))
	defer srv.Close()
	c.claudeModels = srv.URL + "/v1/models?limit=1"
	checkInvalidClaudeKeys(t, h, &hits)
	body := `{"provider":"claude","key":"  ` + testClaudeKey + `  "}`
	checkRefusedClaudeKeys(t, h, &hits, &status, body)
	checkSavedClaudeKey(t, project, c, h, &status, body)
	quotas, err := consoleQuotas(context.Background(), s, project)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, q := range quotas {
		if q["key"] == "claude-2" {
			found = q["kind"] == "api_key"
		}
	}
	if !found {
		t.Fatal("quota row missing key kind", quotas)
	}
	srv.Close()
	if r := consolePost(h, "/provider/key", body); r.Code != 502 || strings.Contains(r.Body.String(), testClaudeKey) {
		t.Fatal(r.Code, r.Body)
	}
	if r := consolePost(h, "/provider/disconnect", `{"provider":"claude","account":"claude-2"}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	if _, err := os.Stat(filepath.Join(project, ".theora", "config", "claude-auth-2.json")); !os.IsNotExist(err) {
		t.Fatal("key not deleted", err)
	}
}

func checkInvalidClaudeKeys(t *testing.T, h http.Handler, hits *atomic.Int32) {
	for _, body := range []string{`{"provider":"codex","key":"` + testClaudeKey + `"}`, `{"provider":"claude","key":""}`, `{"provider":"claude","key":"1234567890123456789"}`, `{"provider":"claude","key":"1234567890 1234567890"}`, `{"provider":"claude","key":"` + strings.Repeat("a", 513) + `"}`, `{"provider":"claude","key":"` + testClaudeKey + `","extra":1}`} {
		if r := consolePost(h, "/provider/key", body); r.Code != 400 {
			t.Fatal(r.Code, r.Body)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("invalid input sent", hits.Load())
	}
}

func checkRefusedClaudeKeys(t *testing.T, h http.Handler, hits, status *atomic.Int32, body string) {
	for code, want := range map[int]int{401: 400, 403: 400, 500: 502, 302: 502} {
		status.Store(int32(code))
		before := hits.Load()
		r := consolePost(h, "/provider/key", body)
		if r.Code != want || strings.Contains(r.Body.String(), testClaudeKey) {
			t.Fatal(code, r.Code, r.Body)
		}
		if code == 401 && !strings.Contains(r.Body.String(), "키가 거부됐습니다") {
			t.Fatal(r.Body)
		}
		if want == 502 && !strings.Contains(r.Body.String(), fmt.Sprint(code)) {
			t.Fatal(r.Body)
		}
		if hits.Load() != before+1 {
			t.Fatal("followed redirect")
		}
	}
}

func checkSavedClaudeKey(t *testing.T, project string, c *consoleControl, h http.Handler, status *atomic.Int32, body string) {
	dir := filepath.Join(project, ".theora", "config")
	if got := accountFiles(dir, "claude"); len(got) != 0 {
		t.Fatal("failed check wrote account", got)
	}
	// An existing OAuth account stays first; API keys append, never replace it.
	writeProviderLogin(t, filepath.Join(dir, "claude-auth.json"), "claude", "subscription", time.Now().Add(time.Hour), time.Now())
	status.Store(200)
	for range 2 {
		r := consolePost(h, "/provider/key", body)
		if r.Code != 200 || strings.Contains(r.Body.String(), testClaudeKey) {
			t.Fatal(r.Code, r.Body)
		}
	}
	path := filepath.Join(dir, "claude-auth-2.json")
	auth, err := codex.LoadAuth(path)
	if err != nil || auth.APIKey != testClaudeKey {
		t.Fatal("key not stored correctly", err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 && info.Mode().Perm() != 0666 {
		t.Fatal(info, err)
	}
	if got := readAccountOrder(dir, "claude", nil); !reflect.DeepEqual(got, []string{"claude", "claude-2"}) {
		t.Fatal(got)
	}
	if files := accountFiles(dir, "claude"); len(files) != 2 {
		t.Fatal("duplicate key added file", files)
	}
	if temps, _ := filepath.Glob(filepath.Join(dir, "login-*.tmp")); len(temps) != 0 {
		t.Fatal("left key temporary files", temps)
	}
	checkClaudeKeyMetadata(t, project, h)
}

func checkClaudeKeyMetadata(t *testing.T, project string, h http.Handler) {
	row := consoleAccount(project, "claude", "claude-2", 2, accountState{})
	raw, _ := json.Marshal(row)
	if row["kind"] != "api_key" || row["name"] != "API 키 …abcd" || row["plan"] != "API 크레딧" || row["expires_at"] != nil || strings.Contains(string(raw), testClaudeKey) {
		t.Fatal("key metadata", string(raw))
	}
	for _, path := range []string{"/api/settings", "/api/snapshot"} {
		if text := servedConsoleText(t, h, path); strings.Contains(text, testClaudeKey) {
			t.Fatal("key in public response", path)
		}
	}
}

func TestConsoleModelsUseKeyAccount(t *testing.T) {
	t.Parallel()
	project := t.TempDir()
	path := writeClaudeKey(t, project, 2)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := consoleModels(ctx, project, "claude"); !errors.Is(err, context.Canceled) {
		t.Fatal("consoleModels did not reach the numbered key account", err)
	}
	// Selection is shared by consoleModels, savedToken and engineRefreshed.
	auth, selected, err := consoleModelAuth(project, "claude")
	if err != nil || selected != path || !auth.IsAPIKey() {
		t.Fatal(selected, err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != testClaudeKey || r.Header.Get("Authorization") != "" {
			t.Error("model headers", r.Header)
		}
		fmt.Fprint(w, `{"data":[{"id":"claude-test"}]}`)
	}))
	defer srv.Close()
	opts := claude.Options(auth)
	opts.ModelsURL = srv.URL
	list, err := consoleModelNames(context.Background(), "claude", auth, opts)
	if err != nil || !reflect.DeepEqual(list.IDs, []string{"claude-test"}) {
		t.Fatal(list, err)
	}
	c := &consoleControl{project: project}
	if c.savedToken("claude") != "" || c.engineRefreshed(context.Background(), "claude", "") {
		t.Fatal("key tried OAuth refresh")
	}
	// Unreadable leading accounts are skipped, and explicit priority beats numbering.
	writeTestFile(t, filepath.Join(project, ".theora", "config", "claude-auth.json"), `{}`)
	if _, selected, err = consoleModelAuth(project, "claude"); err != nil || selected != path {
		t.Fatal(selected, err)
	}
}
