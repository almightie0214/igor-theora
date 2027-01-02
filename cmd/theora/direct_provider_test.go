package main_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

const settingsProviders = "/api/settings/providers"

func TestDirectProviderSettings(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := startConsole(t, home, profile, "")
	var settings struct {
		Roles     config.Roles
		Providers []string
	}
	c.get("/api/settings/roles", &settings)
	for _, id := range []string{"openai", "anthropic", "gemini", "xai", "meta", "coral", "hive", "tokenharbor", "vertex", "google", "typesafe"} {
		if !slices.Contains(settings.Providers, id) {
			t.Fatalf("missing provider %s", id)
		}
		c.call("POST", "/api/accounts", map[string]string{"provider": id}, 400)
	}
	for _, id := range []string{"codex", "claude"} {
		if !slices.Contains(settings.Providers, id) {
			t.Fatalf("missing subscription provider %s", id)
		}
		c.call("POST", "/api/accounts", wire{"provider": id, "key": "invalid"}, 400)
	}
	const missing = "custom:missing"
	if slices.Contains(settings.Providers, missing) {
		t.Fatalf("unexpected provider %s", missing)
	}
	c.call("POST", "/api/accounts", map[string]string{"provider": missing, "key": "invalid"}, 400)
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": allRoles(modelTarget(missing, "chat"))}, 400)
}

func TestCustomProviderAccounts(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	c := startConsole(t, home, profile, "")
	add := func(status int, entries ...config.CustomProvider) {
		c.call("PUT", settingsProviders, config.ProviderSettings{Custom: entries}, status)
	}
	local := config.CustomProvider{ID: "custom:local-2", Format: "chat_completions", BaseURL: "http://127.0.0.1:11434/v1"}
	add(400, local, local)
	for _, invalid := range []config.CustomProvider{
		{ID: "custom:../escape", Format: local.Format, BaseURL: local.BaseURL},
		{ID: "openai", Format: local.Format, BaseURL: local.BaseURL},
		{ID: local.ID, Format: "invalid", BaseURL: local.BaseURL},
		{ID: local.ID, Format: local.Format, BaseURL: "https://key@host.example/v1"},
		{ID: local.ID, Format: local.Format, BaseURL: "file:///not-an-api"},
		{ID: local.ID, Format: local.Format, BaseURL: local.BaseURL, ContextWindow: -1},
	} {
		add(400, invalid)
	}
	add(200, local)
	c.stop()
	cmd := childCLI(t, home, profile, "", "login", local.ID)
	cmd.Stdin = strings.NewReader("\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("register no-key account: %v: %s", err, out)
	}
	c = startConsole(t, home, profile, "")
	var saved config.ProviderSettings
	c.get(settingsProviders, &saved)
	if !reflect.DeepEqual(saved.Custom, []config.CustomProvider{local}) {
		t.Fatal(saved)
	}
	c.call("POST", "/api/accounts", map[string]string{"provider": local.ID, "key": "fixture-private"}, 200)
	c.call("POST", "/api/accounts", map[string]string{"provider": local.ID}, 200)
	raw := c.call("GET", "/api/accounts", nil, 200)
	if !bytes.Contains(raw, []byte(`"kind":"no_key"`)) || bytes.Contains(raw, []byte("fixture-private")) {
		t.Fatal("no-key account missing or credentials exposed")
	}
	key := local.ID + "~2"
	c.call("PUT", "/api/accounts/order", map[string]any{"group": local.ID, "accounts": []string{key, local.ID}}, 200)
	c.call("PUT", "/api/accounts/"+key+"/name", map[string]string{"provider": local.ID, "name": "보조"}, 200)
	empty := config.ProviderSettings{Custom: []config.CustomProvider{}}
	if !bytes.Contains(c.call("PUT", settingsProviders, empty, 400), []byte("계정")) {
		t.Fatal("address removed with live credentials")
	}
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": allRoles(modelTarget(local.ID, "chat"))}, 200)
	doc, err := os.ReadFile(filepath.Join(home, "config", "theora.json"))
	if err != nil || bytes.Contains(doc, []byte("fixture-private")) || !bytes.Contains(doc, []byte("custom_providers")) {
		t.Fatalf("settings: %v", err)
	}
	for _, account := range []string{local.ID, key} {
		c.call("DELETE", "/api/accounts/"+account, nil, 200)
	}
	if !bytes.Contains(c.call("PUT", settingsProviders, empty, 400), []byte("역할")) {
		t.Fatal("address removed while still in use")
	}
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": config.Roles{}}, 200)
	c.call("PUT", settingsProviders, empty, 200)
	if bytes.Contains(c.call("GET", "/api/accounts", nil, 200), []byte(local.ID)) {
		t.Fatal("removed address is still offered")
	}
}

type directAPI struct{ id, format, base, modelPath, catalogPath string }

// tokenHarbor turns down what may cost much unless the request says yes to it, and gives no reason once the credit is out.
const tokenHarbor = "tokenharbor.ai/v1"

// unsized has a list that tells no context size, so the person wrote it down with the address.
const unsized = "custom:chat"

func TestDirectProviderFallbackAndTools(t *testing.T) {
	t.Parallel()
	for _, api := range []directAPI{
		{"openai", "responses", "api.openai.com/v1", "/responses", "/models"},
		{"xai", "responses", "api.x.ai/v1", "/responses", "/models"},
		{"meta", "responses", "api.meta.ai/v1", "/responses", "/models"},
		{"anthropic", "messages", "api.anthropic.com/v1", "/messages", "/models"},
		{"gemini", "gemini", "generativelanguage.googleapis.com/v1beta", "/models/chat:streamGenerateContent", "/models"},
		{"vertex", "gemini", "aiplatform.googleapis.com", "/v1/projects/library/locations/global/publishers/google/models/chat:streamGenerateContent", "/v1beta1/publishers/google/models"},
		{"custom:responses", "responses", "localhost:11434/proxy/v1", "/responses", "/models"},
		{"custom:harbor", "responses", tokenHarbor, "/responses", "/models"},
		{"custom:chat", "chat_completions", "localhost:11434/proxy/v1", "/chat/completions", "/models"},
		{"custom:messages", "messages", "localhost:11434/proxy/v1", "/messages", "/models"},
		{"custom:gemini", "gemini", "localhost:11434/proxy/v1beta", "/models/chat:streamGenerateContent", "/models"},
	} {
		t.Run(api.id, func(t *testing.T) { t.Parallel(); api.chat(t) })
	}
}

func (api directAPI) credential(t *testing.T, r *http.Request) string {
	h := r.Header
	if h.Get("Originator") != "" || h.Get("x-app") != "" || strings.Contains(strings.ToLower(h.Get("anthropic-beta")+h.Get("openai-beta")), "oauth") {
		t.Error("unexpected client identity")
	}
	header := "Authorization"
	if api.format == "messages" {
		header = "x-api-key"
		if h.Get("anthropic-version") == "" {
			t.Error("missing Anthropic version")
		}
	}
	if api.format == "gemini" && api.id != "vertex" {
		header = "x-goog-api-key"
	}
	return readKeyHeader(t, h, header)
}

func readKeyHeader(t *testing.T, h http.Header, header string) string {
	for _, name := range []string{"Authorization", "x-api-key", "x-goog-api-key"} {
		if h.Values(name) != nil && (name != header || h.Get(name) == "") {
			t.Errorf("unexpected %s header", name)
		}
	}
	key := h.Get(header)
	if header == "Authorization" && key != "" {
		var ok bool
		key, ok = strings.CutPrefix(key, "Bearer ")
		if !ok || key == "" {
			t.Error("invalid authorization")
		}
	}
	return key
}

func (api directAPI) catalog(t *testing.T, w http.ResponseWriter, r *http.Request) bool {
	endpoint := r.Host + r.URL.Path
	if api.id == "vertex" && endpoint == "oauth2.googleapis.com/token" {
		parts := strings.Split(r.FormValue("assertion"), ".")
		if len(parts) != 3 {
			t.Error("no service assertion")
			http.Error(w, "bad assertion", 400)
			return true
		}
		payload, err := base64.RawURLEncoding.DecodeString(parts[1])
		var claims struct{ Iss string }
		if err != nil || json.Unmarshal(payload, &claims) != nil || (claims.Iss != "limited@library.invalid" && claims.Iss != "working@library.invalid") {
			t.Error("unexpected service account")
			http.Error(w, "bad issuer", 400)
			return true
		}
		json.NewEncoder(w).Encode(map[string]any{"access_token": strings.TrimSuffix(claims.Iss, "@library.invalid"), "expires_in": 3600})
		return true
	}
	if r.Method == "GET" {
		key := api.credential(t, r)
		if endpoint != api.base+api.catalogPath || key != "limited" {
			t.Errorf("unexpected model discovery: %s", endpoint)
		}
		if api.format == "gemini" {
			io.WriteString(w, `{"models":[{"name":"models/chat","inputTokenLimit":100000,"supported_reasoning_levels":[{"effort":"low"}]}]}`)
		} else if api.id == unsized {
			io.WriteString(w, `{"data":[{"id":"chat","supported_reasoning_levels":[{"effort":"low"}]}]}`)
		} else {
			io.WriteString(w, `{"data":[{"id":"chat","context_window":100000,"supported_reasoning_levels":[{"effort":"low"}],"completion_text_token_price":1}]}`)
		}
		return true
	}
	return false
}

func (api directAPI) chat(t *testing.T) {
	home, profile := testdir.Home(t)
	custom := strings.HasPrefix(api.id, "custom:")
	var limited, success atomic.Int32
	expected := "working"
	if custom {
		expected = ""
	}
	server := testdir.ProviderServer(t, func(w http.ResponseWriter, r *http.Request) {
		if api.catalog(t, w, r) {
			return
		}
		key := api.credential(t, r)
		endpoint := r.Host + r.URL.Path
		if r.Method != "POST" || endpoint != api.base+api.modelPath || r.Header.Get("Accept") != "text/event-stream" || api.format == "gemini" && r.URL.Query().Get("alt") != "sse" {
			t.Errorf("unexpected model request: %s", endpoint)
			http.NotFound(w, r)
			return
		}
		if api.base == tokenHarbor && r.Header.Get("x-th-confirm-spend") != "true" {
			t.Error("the service was not told that the call may cost much")
		}
		if key == "limited" {
			limited.Add(1)
			if api.base == tokenHarbor {
				http.Error(w, "{}", 429)
				return
			}
			w.Header().Set("Retry-After", "0")
			http.Error(w, `{"error":{"code":"insufficient_quota","details":{"error_code":"insufficient_quota"}}}`, 429)
			return
		}
		if key != expected || limited.Load() == 0 {
			t.Error("wrong fallback account")
		}
		api.answer(t, w, r, success.Add(1) > 1)
	})
	c := startConsole(t, home, profile, server)
	if custom {
		entry := config.CustomProvider{ID: api.id, Format: api.format, BaseURL: "http://" + api.base + "/"}
		if api.id == unsized {
			entry.ContextWindow = 100000
		}
		c.call("PUT", settingsProviders, config.ProviderSettings{Custom: []config.CustomProvider{entry}}, 200)
	}
	if api.id == "vertex" {
		for _, name := range []string{"limited", expected} {
			credential := accountVertexCredential(t).(map[string]any)
			credential["service_account"].(map[string]string)["client_email"] = name + "@library.invalid"
			c.call("POST", "/api/accounts", credential, 200)
		}
	} else {
		for _, key := range []string{"limited", expected} {
			c.call("POST", "/api/accounts", map[string]string{"provider": api.id, "key": key}, 200)
		}
	}
	repo := projectRepo(t)
	testdir.Write(t, filepath.Join(repo, "title.txt"), accountBook)
	target := config.Target{Provider: api.id, Model: "chat", Effort: "low"}
	if api.id == "openai" {
		target.ServiceTier = "priority"
	}
	events := c.events(t.Context(), "")
	path := c.createWithModel(repo, "Read title.txt and tell me the title.", "full", target)
	c.waitReply(events, path, accountTitle)
	if success.Load() != 2 || limited.Load() == 0 {
		t.Fatalf("requests limited=%d working=%d", limited.Load(), success.Load())
	}
}

func (api directAPI) answer(t *testing.T, w http.ResponseWriter, r *http.Request, final bool) {
	raw, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(raw))
	if !bytes.Contains(raw, []byte(`"name":"read"`)) || api.id == "openai" && !bytes.Contains(raw, []byte(`"service_tier":"priority"`)) {
		t.Error("missing tools or service tier")
	}
	if api.format == "messages" {
		var msg struct{ System []json.RawMessage }
		if json.Unmarshal(raw, &msg) != nil || len(msg.System) != 1 {
			t.Error("unexpected system instructions")
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	switch api.format {
	case "messages":
		accountMessages(t, w, r, final)
	case "chat_completions":
		accountCompletions(t, w, r, final)
	case "gemini":
		accountGemini(t, w, r, final)
	default:
		accountResponses(t, w, r, final)
	}
}

func TestDirectProviderReaderSearch(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	call := testdir.Call("web_search", "query", "print run", "question", "How many?")
	result := chatQuote("240", "https://example.org/")
	hit := codex.Item{Kind: "web_search_call", Raw: json.RawMessage(`{"type":"web_search_call","status":"completed","action":{"type":"search","sources":[{"url":"https://example.org/"}]}}`)}
	result.Items = append([]codex.Item{hit}, result.Items...)
	reply := testdir.ModelHandler(t, testdir.ByModel(map[string]testdir.Answer{
		"chat": testdir.Steps(testdir.Fixed(testdir.Reply(call)), chatToolReply(t, call.CallID, testdir.Text("240 copies"), "240")),
		"reader": testdir.Check(result, func(req codex.Request) {
			if !slices.ContainsFunc(req.Tools, func(tool codex.ToolSpec) bool { return tool.Builtin == "web_search" }) || req.ServiceTier != "priority" {
				t.Error("missing reader search or priority")
			}
		}),
	}))
	server := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, `{"data":[{"id":"chat","context_window":100000},{"id":"reader","context_window":100000,"supported_reasoning_levels":[{"effort":"low"}]}]}`)
			return
		}
		req, err := testdir.ReadModelRequest(r)
		if err != nil || req.Model == "chat" && r.Host != "localhost:8081" || req.Model == "reader" && r.Host != "api.openai.com" {
			t.Errorf("model route: %s %s %v", req.Model, r.Host, err)
		}
		reply(w, r)
	})
	c := startConsole(t, home, profile, server)
	c.call("PUT", settingsProviders, config.ProviderSettings{Custom: []config.CustomProvider{{ID: "custom:assistant", BaseURL: "http://localhost:8081/v1", Format: "responses"}}}, 200)
	c.call("POST", "/api/accounts", map[string]string{"provider": "custom:assistant"}, 200)
	roles := config.Roles{Reader: []config.Target{{Provider: "openai", Model: "reader", Effort: "low", ServiceTier: "priority"}}, Judge: []config.Target{{Provider: "custom:assistant", Model: "chat"}}}
	c.call("PUT", "/api/settings/roles", map[string]any{"roles": roles}, 200)
	events := c.events(t.Context(), "")
	path := c.createWithModel(projectRepo(t), "Find the print run.", "full", config.Target{Provider: "custom:assistant", Model: "chat"})
	c.waitReply(events, path, "240 copies")
}
