package main

import (
	"bytes"
	"context"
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
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

func newChainProvider(t *testing.T, endpoint string) *fileProvider {
	p := newAccountProvider(t, "codex", endpoint)
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, endpoint, nil)
	}
	for n := 1; n <= 2; n++ {
		key := accountKey("xai", n)
		path := filepath.Join(p.dir, accountFileName("xai", n, ".json"))
		writeProviderLogin(t, path, "xai", key, p.now().Add(24*time.Hour), p.now())
		p.files[key] = &providerFile{path: path}
		if _, err := p.loadClient("xai", p.files[key]); err != nil {
			t.Fatal(err)
		}
		switchClient(p, key, endpoint, nil)
	}
	return p
}

func chainRequest() codex.Request {
	req := switchRequest()
	req.Provider, req.Model, req.Effort = "codex", "first", "high"
	req.Fallback = []codex.Target{{Provider: "xai", Model: "second", Effort: "low", ServiceTier: "default"}, {Provider: "codex", Model: "third", Effort: "xhigh", ServiceTier: "priority"}}
	return req
}

func TestFileProviderFallsToNextModel(t *testing.T) {
	t.Parallel()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if strings.HasPrefix(key, "codex") {
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
			return
		}
		if body["model"] != "second" || body["reasoning"].(map[string]any)["effort"] != "low" || body["service_tier"] != nil || !strings.Contains(fmt.Sprint(body["input"]), "same-question") {
			t.Error(body)
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p := newChainProvider(t, srv.URL)
	var logs bytes.Buffer
	p.logger = slog.New(slog.NewJSONHandler(io.MultiWriter(&logs, accountLogSink(func(data []byte) {
		if strings.Contains(string(data), `"msg":"provider model switch"`) {
			cache := readStateFile(t, p.statePath).CacheKeys["same-key"]
			if cache.Model != "second" || cache.Account != "xai" || cache.Accounts["xai"] != "xai" {
				t.Error("model switch INFO preceded destination cache write", cache)
			}
		}
	})), nil))
	resp, err := p.Complete(context.Background(), chainRequest())
	if err != nil || resp.Provider != "xai" || resp.Model != "second" || resp.Account != "xai" {
		t.Fatal(resp, err)
	}
	assertAccountCalls(t, calls, []string{"codex", "codex-2", "xai"})
	if !strings.Contains(logs.String(), "provider model switch") || !strings.Contains(logs.String(), "codex/first@codex-2") || !strings.Contains(logs.String(), "xai/second@xai") {
		t.Fatal(logs.String())
	}
}

func TestFileProviderFallsToCodexTier(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["model"] != "second" || body["service_tier"] != "priority" || body["reasoning"].(map[string]any)["effort"] != "xhigh" {
			t.Error(body)
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p := newAccountProvider(t, "codex", srv.URL)
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	req := chainRequest()
	req.Provider = "xai"
	req.Fallback = []codex.Target{{Provider: "codex", Model: "second", Effort: "xhigh", ServiceTier: "priority"}}
	resp, err := p.Complete(context.Background(), req)
	if err != nil || resp.Provider != "codex" || resp.Model != "second" {
		t.Fatal(resp, err)
	}
}

func TestFileProviderNextModelUsesAccountOrder(t *testing.T) {
	t.Parallel()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if key == "xai-2" {
			sendFailed(w, "usage_limit_reached", "used")
			return
		}
		if key != "xai" {
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p := newChainProvider(t, srv.URL)
	writeProviderOrder(t, p, `{"xai":["xai-2","xai"]}`, p.now())
	resp, err := p.Complete(context.Background(), chainRequest())
	if err != nil || resp.Account != "xai" {
		t.Fatal(resp, err)
	}
	assertAccountCalls(t, calls, []string{"codex", "codex-2", "xai-2", "xai"})
}

func TestFileProviderReturnsToFirstModel(t *testing.T) {
	t.Parallel()
	var p *fileProvider
	var calls []string
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if strings.HasPrefix(key, "codex") && attempts < 2 {
			attempts++
			writeFullWindow(w, "codex", p.now().Add(2*time.Hour))
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p = newChainProvider(t, srv.URL)
	start := p.now()
	// The 100% windows skip both codex accounts until their reset; the old
	// one-hour cap on a usage cooldown no longer exists (§17.39-3).
	for _, delay := range []time.Duration{0, 59 * time.Minute, time.Hour, 2 * time.Hour} {
		now := start.Add(delay)
		p.now = func() time.Time { return now }
		resp, err := p.Complete(context.Background(), chainRequest())
		want := "xai"
		if delay == 2*time.Hour {
			want = "codex"
		}
		if err != nil || resp.Provider != want {
			t.Fatal(delay, resp, err)
		}
	}
	assertAccountCalls(t, calls, []string{"codex", "codex-2", "xai", "xai", "xai", "codex"})
}

func TestFileProviderRejectedAccountSkipsLaterModels(t *testing.T) {
	t.Parallel()
	for _, both := range []bool{false, true} {
		t.Run(fmt.Sprint(both), func(t *testing.T) {
			var calls []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), `"model":"first"`) {
					t.Error("later model attempted", string(body))
				}
				calls = append(calls, key)
				if both || key == "codex" {
					w.WriteHeader(400)
					fmt.Fprint(w, key+" rejected")
					return
				}
				sendCompleted(w)
			}))
			defer srv.Close()
			p := newAccountProvider(t, "codex", srv.URL)
			for _, key := range []string{"codex", "codex-2"} {
				switchClient(p, key, srv.URL, nil)
			}
			req := chainRequest()
			req.Fallback = []codex.Target{{Provider: "codex", Model: "third", Effort: "high"}}
			resp, err := p.Complete(context.Background(), req)
			var rejected *codex.ErrProviderRejected
			if both {
				if !errors.As(err, &rejected) || !strings.Contains(err.Error(), "codex-2 rejected") {
					t.Fatal(resp, err)
				}
			} else if err != nil || resp.Account != "codex-2" {
				t.Fatal(resp, err)
			}
			assertAccountCalls(t, calls, []string{"codex", "codex-2"})
		})
	}
}

func TestFileProviderRejectedFallsToNextModel(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"missing", "all missing", "outage", "context"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				switch mode {
				case "outage":
					w.WriteHeader(503)
				case "context":
					sendFailed(w, "context_length_exceeded", "too long")
				default:
					sendCompleted(w)
				}
			}))
			defer srv.Close()
			p := newChainProvider(t, srv.URL)
			if strings.Contains(mode, "missing") {
				for _, key := range []string{"codex", "codex-2"} {
					if err := os.Remove(p.files[key].path); err != nil {
						t.Fatal(err)
					}
				}
			}
			if mode == "all missing" {
				for _, key := range []string{"xai", "xai-2"} {
					if err := os.Remove(p.files[key].path); err != nil {
						t.Fatal(err)
					}
				}
			}
			resp, err := p.Complete(context.Background(), chainRequest())
			checkNoModelSwitchResult(t, mode, resp, err, calls)
		})
	}
}

func checkNoModelSwitchResult(t *testing.T, mode string, resp codex.Response, err error, calls int) {
	switch mode {
	case "missing":
		if err != nil || resp.Provider != "xai" || calls != 1 {
			t.Fatal(resp, err, calls)
		}
	case "all missing":
		var rejected *codex.ErrProviderRejected
		if !errors.As(err, &rejected) || calls != 0 {
			t.Fatal(resp, err, calls)
		}
	case "outage":
		if !errors.Is(err, codex.ErrProviderUnavailable) || calls != 6 {
			t.Fatal(resp, err, calls)
		}
	case "context":
		if err != nil || resp.ErrorCode != "context_length_exceeded" || calls != 1 {
			t.Fatal(resp, err, calls)
		}
	}
}

func TestRoleContextTokensIsListMinimum(t *testing.T) {
	t.Parallel()
	role := config.Role{Provider: "xai", Model: "grok-4.7", Effort: "high", Fallback: []config.Role{{Provider: "codex", Model: "gpt-6.1-sol", Effort: "low"}}}
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		fmt.Fprint(w, `{"models":[{"slug":"gpt-6.1-sol","max_context_window":872000}]}`)
	}))
	defer srv.Close()
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	client := codex.NewClient(&codex.Auth{AccessToken: "test", AccountID: "test-account", ExpiresAt: now.Add(time.Hour)}, codex.Options{CatalogURL: srv.URL, Now: func() time.Time { return now }})
	roles := config.Roles{Implementer: role, Reviewer: role, Maestro: role, Briefer: role, Designer: role}
	result, err := runRoles(context.Background(), roles, func(provider string) (*codex.Client, error) {
		if provider != "codex" {
			return nil, codex.ErrNotLoggedIn
		}
		return client, nil
	}, logger)
	if err != nil || result.Implementer.ContextTokens != 500000 || len(result.Implementer.Fallback) != 1 || requests != 1 {
		t.Fatal(result, err, requests)
	}
	if strings.Count(logs.String(), "role context window") != 10 || !strings.Contains(logs.String(), `"minimum":500000`) || !strings.Contains(logs.String(), `"context_tokens":872000`) || !strings.Contains(logs.String(), `"source":"catalog"`) {
		t.Fatal(logs.String())
	}
}

func TestRunStartMissingProvidersLoggedOnce(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sendCompleted(w) }))
	defer srv.Close()
	p := newAccountProvider(t, "xai", srv.URL)
	var logs bytes.Buffer
	p.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	role := config.Role{Provider: "xai", Model: "first", Effort: "high", Fallback: []config.Role{{Provider: "codex", Model: "second", Effort: "high"}, {Provider: "claude", Model: "third", Effort: "high"}}}
	roles := config.Roles{Implementer: role, Reviewer: role, Maestro: role, Briefer: role, Designer: role}
	if err := checkRoleClients(context.Background(), roles, p); err != nil {
		t.Fatal(err)
	}
	if strings.Count(logs.String(), "role provider unavailable at start") != 2 {
		t.Fatal(logs.String())
	}
}

func TestRunStartsWithSecondProviderOnly(t *testing.T) {
	t.Parallel()
	dir := gitProject(t)
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	role := config.Role{Provider: "codex", Model: "first", Effort: "high", ContextTokens: 10000, Fallback: []config.Role{{Provider: "xai", Model: "second", Effort: "low", ContextTokens: 8000}}}
	cfg.Roles = config.Roles{Implementer: role, Reviewer: role, Maestro: role, Briefer: role, Designer: role}
	now := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	path := filepath.Join(dir, ".theora", "config", "xai-auth.json")
	writeProviderLogin(t, path, "xai", "fake-account", now.Add(24*time.Hour), now)
	// Real assembly must pass with no Codex credentials, without calling its catalog.
	deps, closeDeps, err := localRunDeps(t, context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDeps()
	if deps.Roles.Implementer.ContextTokens != 8000 {
		t.Fatal(deps.Roles)
	}
	p := deps.Provider.(*fileProvider)
	p.now = func() time.Time { return now }
	p.wake = "invalid-test-address"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sendCompleted(w) }))
	defer srv.Close()
	switchClient(p, "xai", srv.URL, nil)
	resp, err := p.Complete(context.Background(), chainRequest())
	if err != nil || resp.Provider != "xai" || resp.Model != "second" {
		t.Fatal(resp, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, closeEmpty, err := runDeps(context.Background(), cfg, nil); err == nil {
		closeEmpty()
		t.Fatal("started without any credentials")
	}
}
