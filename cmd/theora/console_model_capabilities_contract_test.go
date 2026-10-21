package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func caseConsoleModelCapabilities(t *testing.T) {
	dir, _, c, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	const cfg = `{"roles":{"reviewer":{"provider":"codex","model":"saved","effort":"ultra","service_tier":"priority"}},"models":{"shown":["xai:kept"],"capabilities":{"xai:kept":{"context_tokens":4321}}}}`
	writeTestFile(t, path, cfg)
	c.models = capabilityModels(t, map[string]string{
		"/hive":   `{"data":[]}`,
		"/codex":  `{"models":[{"slug":"z","max_context_window":900,"supported_reasoning_levels":[{"effort":"ultra"},{"effort":"low"},{"effort":"max"},{"effort":"xhigh"},{"effort":"high"},{"effort":"medium"}],"service_tiers":[{"id":"priority","name":"Fast","description":"Additional usage"}]},{"slug":"a","max_context_window":800,"supported_reasoning_levels":[],"service_tiers":[]},{"slug":"no-window","supported_reasoning_levels":[{"effort":"high"}]},{"slug":"shared"}]}`,
		"/claude": `{"data":[{"id":"claude-new","max_input_tokens":1000000,"supported_reasoning_levels":[{"effort":"max"},{"effort":"high"}]},{"id":"claude-opus-9"}]}`,
		"/coral":  `{"data":[{"id":"deepseek","context_length":1048576,"reasoning":{"supported_efforts":["low","high","max"]}},{"id":"shared","context_length":777}]}`,
		"/xai":    `{"data":[{"id":"grok-max-ultra-fast","context_length":600000},{"id":"grok-new","context_length":700000,"supported_reasoning_levels":[{"effort":"high"},{"effort":"low"}],"service_tiers":[{"id":"actual-tier-id","name":"Fast"}]},{"id":"kept"}]}`,
	})
	got := readModelResponse(t, h)
	checkConsoleCapabilities(t, got)
	checkSavedModelEfforts(t)
	var settings struct{ Models map[string][]consoleModelItem }
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil || !reflect.DeepEqual(settings.Models, map[string][]consoleModelItem{"codex": {}, "claude": {}, "xai": {{ID: "kept", ContextTokens: 4321, Listed: true}}, "coral": {}, "hive": {}}) {
		t.Fatal("cached metadata differs", settings, err)
	}
	checkCapabilityFailure(t, c, h)
	checkWindowMeasure(t, c, h)

	c.models = capabilityModels(t, map[string]string{"/codex": `{"models":[{"slug":"z","max_context_window":901}]}`, "/claude": `{"data":[]}`, "/xai": `{"data":[]}`, "/coral": `{"data":[]}`, "/hive": `{"data":[]}`})
	got = readModelResponse(t, h)
	if !got.Status["codex"].OK || !reflect.DeepEqual(got.Codex[2], consoleModelItem{ID: "z", ProviderTokens: 901, ContextTokens: 901, Listed: true}) {
		t.Fatal("old capability retained", got)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != cfg {
		t.Fatal("lookup changed stored selection", string(data), err)
	}
}

func checkSavedModelEfforts(t *testing.T) {
	dir, s, _, h := writeConsole(t)
	chat, _, err := s.AddDesignTurn(context.Background(), 0, store.DesignTurnInput{Text: "fixture"}, time.Now())
	designOK(t, err)
	for _, levels := range []string{``, `,"reasoning_efforts":[]`, `,"reasoning_efforts":["low","high"]`} {
		for _, effort := range []string{"max", "low", ""} {
			for _, saved := range []bool{false, true} {
				stored := "other"
				if saved && effort != "" {
					stored = effort
				}
				writeTestFile(t, filepath.Join(dir, ".theora", "config", "theora.json"), fmt.Sprintf(`{"roles":{"reviewer":{"provider":"claude","model":"opus","effort":%q}},"models":{"shown":["claude:opus"],"capabilities":{"claude:opus":{"context_tokens":1234%s}}}}`, stored, levels))
				code, text := 400, "모델 provider와 effort를 확인하세요"
				if effort != "" && (saved || levels == `` || effort == "low" && levels != `,"reasoning_efforts":[]`) {
					code, text = 200, `"effort":"`+effort+`"`
				}
				body := fmt.Sprintf(`{"chat":%d,"model":{"provider":"claude","model":"opus","effort":%q}}`, chat, effort)
				designStatus(t, consolePost(h, "/design/model", body), code, text)
			}
		}
	}
}

func capabilityModels(t *testing.T, bodies map[string]string) func(context.Context, string, string) (consoleModelList, error) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("missing model authentication")
		}
		w.Write([]byte(bodies[r.URL.Path]))
	}))
	t.Cleanup(server.Close)
	return func(ctx context.Context, _ string, provider string) (consoleModelList, error) {
		auth := &codex.Auth{Provider: provider, AccessToken: "test-access", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
		opts := providerOptions(provider, auth)
		opts.ModelsURL, opts.CatalogURL = server.URL+"/"+provider, server.URL+"/"+provider
		return consoleModelNames(ctx, provider, auth, opts)
	}
}

func checkWindowMeasure(t *testing.T, c *consoleControl, h http.Handler) {
	project := c.project
	writeTestFile(t, authPath(project, "hive"), `{"provider":"hive","api_key":"hive-measure-key-0123456789"}`)
	configPath := filepath.Join(project, ".theora", "config", "theora.json")
	before, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	fake := newMeasureFake(t)
	fake.use(c)
	checkMeasureParts(t, h, fake)
	after, err := os.ReadFile(configPath)
	if err != nil || !bytes.Equal(after, before) {
		t.Fatal("measurement wrote settings", string(after), err)
	}
	checkMeasureSerial(t, c, h, fake)
	checkMeasureNoRefresh(t, c, h)
	checkMeasureRefusal(t, c, h, fake)
	checkMeasureCancelled(t, h, fake)
}

// A measurement is a console read, so it never refreshes an OAuth token: the
// engine owns refresh (§1.2·§8.1·§18.9). An expired account therefore fails
// without contacting the token endpoint or rewriting the credential file.
func checkMeasureNoRefresh(t *testing.T, c *consoleControl, h http.Handler) {
	exchanges := 0
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchanges++
		w.Write([]byte(`{"access_token":"exchanged-access","refresh_token":"exchanged-refresh","expires_in":3600}`))
	}))
	defer tokens.Close()
	path := authPath(c.project, "codex")
	writeTestFile(t, path, `{"provider":"codex","access_token":"stale-access","refresh_token":"stale-refresh","account_id":"acct","expires_at":"2020-01-01T00:00:00Z"}`)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fake := newMeasureFake(t)
	previous := c.providerPreset
	c.providerPreset = func(name string, auth *codex.Auth) codex.Options {
		opts := previous(name, auth)
		opts.URL, opts.TokenURL = fake.server.URL, tokens.URL
		return opts
	}
	defer func() { c.providerPreset = previous }()

	r := consolePost(h, "/settings/models/measure", `{"provider":"codex","model":"gpt-6","window":true}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"context_tokens":0`) || strings.Contains(r.Body.String(), `"window_error":""`) {
		t.Fatal("expired account", r.Code, r.Body)
	}
	if exchanges != 0 {
		t.Fatal("measurement exchanged a refresh token", exchanges)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, before) {
		t.Fatal("measurement rewrote credentials", string(after), err)
	}
}

// checkMeasureParts covers the requested items: both together, the window
// alone, and a window that fails while the strengths succeed.
func checkMeasureParts(t *testing.T, h http.Handler, fake *measureFake) {
	r := consolePost(h, "/settings/models/measure", `{"provider":"hive","model":"deepseek-ai/deepseek-v4.1-flash-1017","window":true,"efforts":true}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"context_tokens":4096`) ||
		!strings.Contains(r.Body.String(), `"reasoning_efforts":["low","medium","high"]`) ||
		!strings.Contains(r.Body.String(), `"window_error":""`) {
		t.Fatal(r.Code, r.Body)
	}
	// Measuring only the window leaves the strengths alone.
	r = consolePost(h, "/settings/models/measure", `{"provider":"hive","model":"m","window":true}`)
	if r.Code != 200 || strings.Contains(r.Body.String(), "reasoning_efforts") || !strings.Contains(r.Body.String(), `"context_tokens":4096`) {
		t.Fatal("window only", r.Code, r.Body)
	}
	// A failed window still returns the strengths and its own error.
	fake.setWindowStatus(500)
	defer fake.setWindowStatus(0)
	r = consolePost(h, "/settings/models/measure", `{"provider":"hive","model":"glm","window":true,"efforts":true}`)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"reasoning_efforts":["low","medium","high"]`) ||
		!strings.Contains(r.Body.String(), `"context_tokens":0`) ||
		!strings.Contains(r.Body.String(), `"window_error":"`) || strings.Contains(r.Body.String(), `"window_error":""`) {
		t.Fatal("window failure", r.Code, r.Body)
	}
}

// Two measurements at once do not overlap. Every step is a signal on the
// measurement boundary: the fake holds the first request, the server reports
// when the second request is actually waiting for the slot, and only then is
// the first released. Removing the slot makes the second request reach the
// provider instead of waiting, which fails here immediately.
func checkMeasureSerial(t *testing.T, c *consoleControl, h http.Handler, fake *measureFake) {
	for len(fake.arrived) > 0 {
		<-fake.arrived
	}
	queued := make(chan struct{}, 4)
	c.measureQueued = func() { queued <- struct{}{} }
	defer func() { c.measureQueued = nil }()
	hold := make(chan struct{})
	fake.setHold(hold)
	defer fake.setHold(nil)
	release := sync.OnceFunc(func() { close(hold) })
	defer release()

	first := runMeasure(h, contractContext(t), `{"provider":"hive","model":"m","window":true}`)
	awaitSignal(t, fake.arrived)
	second := runMeasure(h, contractContext(t), `{"provider":"hive","model":"m","window":true}`)
	select {
	case <-queued:
		// The second request found the slot taken and is waiting for it.
	case <-fake.arrived:
		t.Fatal("the second measurement reached the provider while the first ran")
	case <-contractContext(t).Done():
		t.Fatal("the second measurement never reached the slot")
	}
	release()
	if code := <-first; code != 200 {
		t.Fatal("first measurement", code)
	}
	if code := <-second; code != 200 {
		t.Fatal("second measurement", code)
	}
	if hits, peak := fake.counts(); peak != 1 || hits < 2 {
		t.Fatal("measurements", hits, peak)
	}
}

// runMeasure posts one measurement on its own goroutine and returns its code.
func runMeasure(h http.Handler, ctx context.Context, body string) <-chan int {
	done := make(chan int, 1)
	go func() {
		req := httptest.NewRequest("POST", "http://localhost:1234/settings/models/measure", strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		done <- out.Code
	}()
	return done
}

// A provider without an account or a request naming no part to measure is
// refused before any provider request.
func checkMeasureRefusal(t *testing.T, c *consoleControl, h http.Handler, fake *measureFake) {
	hits, _ := fake.counts()
	if r := consolePost(h, "/settings/models/measure", `{"provider":"coral","model":"deepseek","window":true}`); r.Code != 400 {
		t.Fatal("provider without an account", r.Code, r.Body)
	} else if after, _ := fake.counts(); after != hits {
		t.Fatal("measurement without an account was queried", after-hits)
	}
	for name, body := range map[string]string{
		"empty measurement": `{"provider":"hive","model":"m"}`,
		"unknown field":     `{"provider":"hive","model":"m","window":true,"extra":1}`,
	} {
		if r := consolePost(h, "/settings/models/measure", body); r.Code != 400 {
			t.Fatal(name, r.Code, r.Body)
		}
	}
}

// A cancelled request stops its measurement instead of waiting for an answer:
// the handler returns before the held provider request is released, with no
// window and the failure in window_error.
func checkMeasureCancelled(t *testing.T, h http.Handler, fake *measureFake) {
	for len(fake.arrived) > 0 {
		<-fake.arrived
	}
	hold := make(chan struct{})
	fake.setHold(hold)
	defer fake.setHold(nil)
	defer close(hold)
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	done := make(chan string, 1)
	go func() {
		req := httptest.NewRequest("POST", "http://localhost:1234/settings/models/measure", strings.NewReader(`{"provider":"hive","model":"m","window":true}`)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		done <- out.Body.String()
	}()
	awaitSignal(t, fake.arrived)
	cancel()
	select {
	case body := <-done:
		if !strings.Contains(body, `"context_tokens":0`) || strings.Contains(body, `"window_error":""`) {
			t.Fatal("cancelled measurement", body)
		}
	case <-contractContext(t).Done():
		t.Fatal("cancelled measurement kept running")
	}
}

// measureFake answers like Hive and records the request count and the largest
// overlap of its measurement requests. A non-nil hold keeps a request open
// until the test closes it.
type measureFake struct {
	mu         sync.Mutex
	status     int
	hits       int
	live, peak int
	hold       chan struct{}
	arrived    chan struct{}
	server     *httptest.Server
}

// newMeasureFake serves a window of 4096 accepted output tokens and the
// strengths low, medium and high.
func newMeasureFake(t *testing.T) *measureFake {
	f := &measureFake{arrived: make(chan struct{}, 16)}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		status := f.status
		f.hits, f.live = f.hits+1, f.live+1
		f.peak = max(f.peak, f.live)
		hold := f.hold
		f.mu.Unlock()
		defer func() { f.mu.Lock(); f.live--; f.mu.Unlock() }()
		select {
		case f.arrived <- struct{}{}:
		default:
		}
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		if r.Header.Get("Authorization") != "Bearer hive-measure-key-0123456789" {
			t.Error("measurement did not use the first account's key", r.Header)
		}
		var body struct {
			MaxTokens       int    `json:"max_tokens"`
			ReasoningEffort string `json:"reasoning_effort"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid measurement body")
		}
		if status != 0 && body.MaxTokens > 2 {
			w.WriteHeader(status)
			w.Write([]byte(`{"error":{"message":"Internal Server Error"}}`))
			return
		}
		if body.MaxTokens > 4094 {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"message":"Please reduce the length of the messages or completion"}}`))
			return
		}
		if body.ReasoningEffort != "" && body.ReasoningEffort != "low" && body.ReasoningEffort != "medium" && body.ReasoningEffort != "high" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":{"message":"unsupported reasoning effort"}}`))
			return
		}
		w.Write([]byte("data: {\"object\":\"chat.completion.chunk\",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":1}}\n\ndata: [DONE]\n\n"))
	}))
	t.Cleanup(f.server.Close)
	return f
}

// setWindowStatus makes every window probe above one token answer status.
func (f *measureFake) setWindowStatus(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

func (f *measureFake) setHold(hold chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hold = hold
}

func (f *measureFake) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits, f.peak
}

func (f *measureFake) use(c *consoleControl) {
	c.providerPreset = func(name string, auth *codex.Auth) codex.Options {
		opts := providerOptions(name, auth)
		opts.URL = f.server.URL
		return opts
	}
}

func checkCapabilityFailure(t *testing.T, c *consoleControl, h http.Handler) {
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		return consoleModelList{}, errors.New("catalog offline")
	}
	got := readModelResponse(t, h)
	for provider, items := range got.lists() {
		if got.Status[provider].OK || got.Status[provider].Error != "catalog offline" {
			t.Fatal(provider, got.Status)
		}
		for _, item := range items {
			if item.Listed || !item.CapabilityLookupFailed || !reflect.DeepEqual(item.ModelCapabilities, codex.ModelCapabilities{}) {
				t.Fatal("stale support after failure", provider, item)
			}
		}
	}
	if len(got.Codex) != 2 || got.Codex[1].ID != "saved" {
		t.Fatal("saved model disappeared", got.Codex)
	}
	var settings struct{ Models map[string][]consoleModelItem }
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil || !reflect.DeepEqual(settings.Models, map[string][]consoleModelItem{"codex": {}, "claude": {}, "xai": {{ID: "kept", ContextTokens: 4321, Listed: true}}, "coral": {}, "hive": {}}) {
		t.Fatal("cached failure differs", settings, err)
	}
	if c.catalogByProvider["codex"]["z"] != 900 || c.catalogByProvider["xai"]["grok-new"] != 700000 {
		t.Fatal("failure lost context windows", c.catalogByProvider)
	}
}

func checkConsoleCapabilities(t *testing.T, got modelResponse) {
	want := map[string][]consoleModelItem{
		"hive": {},
		"codex": {
			{ID: "a", ProviderTokens: 800, ContextTokens: 800, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{}, ServiceTiers: []codex.ServiceTier{}}},
			{ID: "gpt-6.1-sol", ContextTokens: 1050000},
			{ID: "no-window", Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"high"}}},
			{ID: "saved"},
			{ID: "shared", Listed: true},
			{ID: "z", ProviderTokens: 900, ContextTokens: 900, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"low", "medium", "high", "xhigh", "max"}, ServiceTiers: []codex.ServiceTier{{ID: "priority", Name: "Fast", Description: "Additional usage"}}}},
		},
		"coral": {
			{ID: "deepseek", ProviderTokens: 1048576, ContextTokens: 1048576, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"low", "high", "max"}}},
			{ID: "shared", ProviderTokens: 777, ContextTokens: 777, Listed: true},
		},
		"claude": {
			{ID: "claude-new", ProviderTokens: 1000000, ContextTokens: 1000000, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"high", "max"}}},
			{ID: "claude-opus-9", ContextTokens: 1000000, Listed: true},
		},
		"xai": {
			{ID: "grok-max-ultra-fast", ProviderTokens: 600000, ContextTokens: 600000, Listed: true},
			{ID: "grok-new", ProviderTokens: 700000, ContextTokens: 700000, Listed: true, ModelCapabilities: codex.ModelCapabilities{ReasoningEfforts: []string{"low", "high"}, ServiceTiers: []codex.ServiceTier{{ID: "actual-tier-id", Name: "Fast"}}}},
			{ID: "kept", ContextTokens: 4321, Listed: true},
		},
	}
	if !reflect.DeepEqual(got.lists(), want) {
		t.Fatalf("model order/context/support: got %#v; want %#v", got.lists(), want)
	}
	if len(got.Status) != len(want) {
		t.Fatal("provider statuses", got.Status)
	}
	for provider := range want {
		if !got.Status[provider].OK {
			t.Fatal(provider, got.Status[provider])
		}
	}
}
