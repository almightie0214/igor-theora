package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

func TestAccountSecrets(t *testing.T) {
	t.Run("provider and snapshot", checkSecretsProvider)
	t.Run("account writes", checkSecretsAccountWrites)
	t.Run("portal", checkSecretsPortal)
	t.Run("judge and toggle", checkSecretsJudge)
	t.Run("embedding", checkSecretsEmbedding)
	t.Run("console keys", checkSecretsConsoleKeys)
	t.Run("Gemini reasoning ownership", checkGeminiReasoningOwner)
	t.Run("Gemini run", checkGeminiRun)
}

func checkSecretsProvider(t *testing.T) {
	testHome(t)
	project, _, _, h := writeConsole(t)
	const auth = `{"provider":"codex","api_key":"secrets-provider-key"}`
	writeTestFile(t, settingsFileIn("codex-auth.json"), auth)
	connected := func() bool {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/snapshot", nil))
		var snapshot struct {
			Providers []struct {
				ID        string
				Connected bool
			}
		}
		if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &snapshot) != nil {
			t.Fatal(out.Code, out.Body)
		}
		for _, p := range snapshot.Providers {
			if p.ID == "codex" {
				return p.Connected
			}
		}
		t.Fatal("codex provider missing")
		return false
	}
	if connected() {
		t.Fatal("legacy credential connected snapshot")
	}
	p := newFileProvider(project, nil)
	_, err := p.client(t.Context(), "codex")
	var rejected *codex.ErrProviderRejected
	if !errors.As(err, &rejected) || !strings.Contains(rejected.Body, "not logged in") {
		t.Fatal("legacy credential selected", err)
	}
	writeTestFile(t, secretsFileIn("codex-auth.json"), auth)
	if !connected() {
		t.Fatal("secrets credential not connected")
	}
	client, err := p.client(t.Context(), "codex")
	if err != nil || client == nil || p.files["codex"].path != secretsFileIn("codex-auth.json") {
		t.Fatal("secrets credential not selected", err)
	}
	designOK(t, os.Remove(settingsFileIn("codex-auth.json")))
	designOK(t, logoutAccount(project, "codex", "codex"))
	assertFileAbsent(t, secretsFileIn("codex-auth.json"))
	assertFileAbsent(t, settingsFileIn("codex-auth.json"))
	assertSecretsSettings(t)
}

func checkSecretsAccountWrites(t *testing.T) {
	testHome(t)
	project, _, c, h := writeConsole(t)
	c.wakeEngine = func(string, string) {}
	assertFileAbsent(t, secretsDir())
	designOK(t, addAccount(t.Context(), "codex", project, loginWriter("codex", "first", "")))
	assertPrivateFile(t, secretsFileIn("codex-auth.json"))
	info, err := os.Stat(secretsDir())
	if err != nil || !info.IsDir() {
		t.Fatal(info, err)
	}
	if perm := info.Mode().Perm(); perm != 0700 && perm != 0777 {
		t.Fatalf("secrets directory mode %o", perm)
	}
	designOK(t, addAccount(t.Context(), "codex", project, loginWriter("codex", "second", "")))
	for _, req := range [][2]string{
		{"/provider/order", `{"provider":"codex","accounts":["codex-2","codex"]}`},
		{"/provider/credits", `{"account":"codex","allow":true}`},
	} {
		out := consolePost(h, req[0], req[1])
		if out.Code != 200 {
			t.Fatal(req[0], out.Code, out.Body)
		}
	}
	doc := storedAccountOrder(t, secretsDir())
	assertStoredOrder(t, doc, "codex", []string{"codex-2", "codex"})
	if !consoleCredits(secretsDir(), consoleAccounts(project))["codex"] {
		t.Fatal("credits not saved")
	}
	for _, name := range []string{"accounts.json", "credits.json"} {
		assertPrivateFile(t, secretsFileIn(name))
		assertFileAbsent(t, settingsFileIn(name))
	}
	assertSecretsSettings(t)
}

func checkSecretsPortal(t *testing.T) {
	testHome(t)
	project, _, c, _ := writeConsole(t)
	c.closing = true
	const auth = `{"provider":"hive","api_key":"portal-key"}`
	const session = `{"org_id":"77"}`
	writeTestFile(t, settingsFileIn("hive-auth.json"), auth)
	writeTestFile(t, settingsFileIn("hive-auth.portal.json"), session)
	body := []byte(`{"provider":"hive","key":"hive"}`)
	_, code, err := c.portalLogin(t.Context(), body, consoleTarget{})
	if code != 400 || !errors.Is(err, errInvalidAccount) {
		t.Fatal("legacy portal account accepted", code, err)
	}
	writeTestFile(t, secretsFileIn("hive-auth.json"), auth)
	if row := consoleAccount(project, "hive", "hive", 1, accountState{}); row["portal"] != false {
		t.Fatal("legacy portal session visible", row)
	}
	writeTestFile(t, secretsFileIn("hive-auth.portal.json"), session)
	if row := consoleAccount(project, "hive", "hive", 1, accountState{}); row["portal"] != true {
		t.Fatal("secrets portal session missing", row)
	}
	_, code, err = c.portalLogin(t.Context(), body, consoleTarget{})
	if code != 409 || errors.Is(err, errInvalidAccount) {
		t.Fatal("secrets account failed validation", code, err)
	}
	for _, name := range []string{"hive-auth.json", "hive-auth.portal.json"} {
		designOK(t, os.Remove(settingsFileIn(name)))
	}
	assertSecretsSettings(t)
}

func checkSecretsJudge(t *testing.T) {
	testHome(t)
	for _, provider := range []string{"typesafe", "google"} {
		settings := &config.Judge{Provider: provider, Model: "test-model"}
		name := provider + "-auth.json"
		writeTestFile(t, settingsFileIn(name), `{"api_key":"legacy-key"}`)
		ready, err := judgeActive(t.Context(), secretsDir(), settings)
		if err != nil || ready {
			t.Fatal(provider, "legacy key ready", ready, err)
		}
		writeTestFile(t, secretsFileIn(name), `{"api_key":"secret-key"}`)
		ready, err = judgeActive(t.Context(), secretsDir(), settings)
		if err != nil || !ready {
			t.Fatal(provider, "secrets key unavailable", ready, err)
		}
		writeTestFile(t, secretsFileIn("judge.json"), `{"enabled":false}`)
		if !(liveJudge{dir: secretsDir(), settings: settings}).Ready() {
			t.Fatal("secret toggle controlled judge")
		}
		writeTestFile(t, settingsFileIn("judge.json"), `{"enabled":false}`)
		ready, err = judgeActive(t.Context(), secretsDir(), settings)
		if err != nil || ready {
			t.Fatal(provider, "settings toggle ignored", ready, err)
		}
		designOK(t, os.Remove(settingsFileIn("judge.json")))
		designOK(t, os.Remove(settingsFileIn(name)))
	}
	assertSecretsSettings(t)
}

func checkSecretsEmbedding(t *testing.T) {
	testHome(t)
	writeTestFile(t, settingsFileIn(googleAuthFile), `{"api_key":"legacy-key"}`)
	var calls atomic.Int32
	client := &http.Client{Transport: judgeTestTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.Header.Get("x-goog-api-key") != "embedding-secret" {
			t.Error("embedding used wrong key")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"embeddings":[{"values":[1,2,3]}]}`)), Header: make(http.Header)}, nil
	})}
	live := liveEmbedder{dir: secretsDir(), settings: &config.Retrieval{Method: "embedding", Provider: "gemini", Model: "gemini-embedding-001"}, http: client}
	_, _, err := live.Embed(t.Context(), []string{"query"}, true)
	if !errors.Is(err, errEmbedderOff) || calls.Load() != 0 {
		t.Fatal("legacy embedding key used", err, calls.Load())
	}
	writeTestFile(t, secretsFileIn(googleAuthFile), `{"api_key":"embedding-secret"}`)
	vectors, _, err := live.Embed(t.Context(), []string{"query"}, true)
	if err != nil || calls.Load() != 1 || len(vectors) != 1 || len(vectors[0]) != 3 {
		t.Fatal("embedding secrets key unavailable", vectors, err)
	}
	designOK(t, os.Remove(settingsFileIn(googleAuthFile)))
	assertSecretsSettings(t)
}

func checkSecretsConsoleKeys(t *testing.T) {
	testHome(t)
	project, _, c, h := writeConsole(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer saved-key" && r.Header.Get("x-goog-api-key") != "saved-key" {
			t.Error("missing verification credential")
		}
		w.WriteHeader(200)
	}))
	defer server.Close()
	c.judgeModels, c.googleModels = server.URL, server.URL
	for _, provider := range []string{"typesafe", "google"} {
		name := provider + "-auth.json"
		writeTestFile(t, settingsFileIn(name), `{"api_key":"legacy-key"}`)
		settings, err := consoleSettings(project)
		designOK(t, err)
		field := "key"
		if provider == "google" {
			field = "google_key"
		}
		if settings["judge"].(consoleRow)[field] != false {
			t.Fatal("settings showed legacy key", settings["judge"])
		}
		out := consolePost(h, "/judge/key", fmt.Sprintf(`{"service":%q,"key":"saved-key"}`, provider))
		if out.Code != 200 {
			t.Fatal(out.Code, out.Body)
		}
		assertPrivateFile(t, secretsFileIn(name))
		if readAPIKey(secretsDir(), name) != "saved-key" {
			t.Fatal("key not saved in secrets")
		}
		settings, err = consoleSettings(project)
		designOK(t, err)
		if settings["judge"].(consoleRow)[field] != true {
			t.Fatal("settings missed saved key", settings["judge"])
		}
		out = consolePost(h, "/judge/delete", fmt.Sprintf(`{"service":%q}`, provider))
		if out.Code != 200 {
			t.Fatal(out.Code, out.Body)
		}
		assertFileAbsent(t, secretsFileIn(name))
		if readAPIKey(settingsDir(), name) != "legacy-key" {
			t.Fatal("delete changed old-path file")
		}
		designOK(t, os.Remove(settingsFileIn(name)))
	}
	if calls.Load() != 2 {
		t.Fatal("unexpected key verification calls", calls.Load())
	}
	out := consolePost(h, "/judge/enabled", `{"enabled":false}`)
	if out.Code != 200 || judgeEnabled() {
		t.Fatal("settings toggle not saved", out.Code, out.Body)
	}
	assertPrivateFile(t, settingsFileIn("judge.json"))
	assertFileAbsent(t, secretsFileIn("judge.json"))
	assertSecretsSettings(t)
}

func checkGeminiReasoningOwner(t *testing.T) {
	input := []codex.Item{
		{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","id":"rs_codex","gemini_signature":"signature","call_id":"call"}`)},
		{Kind: "reasoning", Raw: json.RawMessage(`{"type":"thinking","thinking":"thought","signature":"claude-signature"}`)},
		{Kind: "function_call", CallID: "call", Name: "read", Arguments: `{}`},
	}
	for _, tc := range []struct {
		provider string
		switched bool
		index    int
	}{
		{"vertex", false, 0}, {"claude", false, 1}, {"vertex", true, -1},
	} {
		got := providerReasoning(input, tc.provider, tc.switched)
		want := 1
		if tc.index >= 0 {
			want++
		}
		if len(got) != want || got[len(got)-1].Kind != "function_call" {
			t.Fatal(got)
		}
		if tc.index >= 0 && string(got[0].Raw) != string(input[tc.index].Raw) {
			t.Fatal("wrong provider's reasoning", got)
		}
	}
	if len(input) != 3 || reasoningOwner(input[0].Raw) != "vertex" {
		t.Fatal("reasoning input mutated")
	}
}

func checkGeminiRun(t *testing.T) {
	projectHome(t)
	project, s := projectStore(t)
	clock := &usageWireClock{at: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)}
	clock.end, _ = contractDeadline(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			fmt.Fprint(w, `{"access_token":"run-token","expires_in":3600}`)
			return
		}
		n := int(calls.Add(1))
		if n > 3 {
			t.Error("unexpected extra Gemini turn")
			http.Error(w, "fixture exhausted", 400)
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if r.Header.Get("Authorization") != "Bearer run-token" {
			t.Error("wrong run bearer")
		}
		for prior := 1; prior < n; prior++ {
			if !strings.Contains(string(raw), fmt.Sprintf(`"thoughtSignature":"run-signature-%d"`, prior)) {
				t.Error("lost thought signature", prior)
			}
		}
		if strings.Count(string(raw), `"functionResponse"`) != n-1 {
			t.Error("missing tool response", string(raw))
		}
		name, args := "list_dir", `{"path":"."}`
		if n == 3 {
			name, args = "reply", `{"text":"answer"}`
		}
		fmt.Fprintf(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"functionCall\":{\"name\":%q,\"args\":%s},\"thoughtSignature\":\"run-signature-%d\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":100,\"candidatesTokenCount\":5,\"thoughtsTokenCount\":2,\"cachedContentTokenCount\":10}}\n\n", name, args, n)
	}))
	defer server.Close()
	p := newFileProviderAt(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)), clock.Now)
	p.wake = "invalid-test-address"
	path := filepath.Join(p.dir, "vertex-auth.json")
	writeTestFile(t, path, `{"provider":"vertex","service_account":`+consoleServiceJSON(t)+`}`)
	auth, err := codex.LoadAuth(path)
	designOK(t, err)
	opts := providerOptions("vertex", auth)
	opts.URL, opts.TokenURL, opts.Now = server.URL+"/model", server.URL+"/token", clock.Now
	p.files["vertex"] = &providerFile{path: path, checked: clock.Now(), auth: auth, current: codex.NewClient(auth, opts)}
	usageWireRun(t, contractContext(t), s, project, p, clock, usageWireCase{provider: "vertex"})
	if calls.Load() != 3 {
		t.Fatal("Gemini did not finish two tool round trips", calls.Load())
	}
}

func assertSecretsSettings(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(settingsDir())
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	designOK(t, err)
	for _, entry := range entries {
		if entry.Name() != "theora.json" && entry.Name() != "judge.json" {
			t.Errorf("secret remains in settings: %s", entry.Name())
		}
	}
}
