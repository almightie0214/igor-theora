package main

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func emptyConsoleModels(context.Context, string, string) (consoleModelList, error) {
	return consoleModelList{}, nil
}

func modelConsole(t *testing.T) (string, *consoleControl, http.Handler) {
	dir, _, c, h := writeConsole(t)
	cliRoutePATH(t, false)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("missing bearer")
		}
		switch r.URL.Path {
		case "/codex":
			w.Write([]byte(`{"models":[{"slug":"gpt-6-astra","max_context_window":872000},{"slug":"gpt-6.1-sol","max_context_window":872000}]}`))
		case "/claude":
			if r.Header.Get("anthropic-version") != "2023-06-01" || !strings.Contains(r.Header.Get("anthropic-beta"), "oauth-2025-04-20") || r.Header.Get("User-Agent") != "claude-cli/test" {
				t.Error("missing Claude headers", r.Header)
			}
			w.Write([]byte(`{"data":[{"id":"claude-opus-5-5","max_input_tokens":200000},{"id":"claude-sonnet-5-5","max_input_tokens":1000000},{"id":"claude-fable-5-1","max_input_tokens":1000000},{"id":"claude-no-window"}]}`))
		case "/vertex":
			w.Write([]byte(`{"publisherModels":[]}`))
		case "/hive", "/tokenharbor":
			w.Write([]byte(`{"data":[]}`))
		case "/coral":
			w.Write([]byte(`{"data":[{"id":"deepseek","context_length":1048576}]}`))
		case "/xai":
			w.Write([]byte(`{"data":[{"id":"grok-4.7","context_length":600000},{"id":"grok-unknown"}]}`))
		default:
			t.Error("unexpected endpoint", r.URL)
			http.Error(w, "unexpected", 500)
		}
	}))
	t.Cleanup(server.Close)
	c.models = func(ctx context.Context, project, provider string) (consoleModelList, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 10*time.Second {
			t.Error("missing lookup deadline")
		}
		auth := &codex.Auth{Provider: provider, AccessToken: "test-access", UserAgent: "claude-cli/test", ExpiresAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)}
		opts := providerOptions(provider, auth)
		opts.ModelsURL = server.URL + "/" + provider
		opts.CatalogURL = server.URL + "/" + provider
		if provider == "vertex" {
			opts.CatalogURL = ""
		}
		opts.TokenURL = server.URL + "/unexpected-refresh"
		return consoleModelNames(ctx, provider, auth, opts)
	}
	return dir, c, h
}

func readModelResponse(t *testing.T, h http.Handler) modelResponse {
	var result modelResponse
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings/models")), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

type modelResponse struct {
	Codex       []consoleModelItem            `json:"codex"`
	Claude      []consoleModelItem            `json:"claude"`
	Coral       []consoleModelItem            `json:"coral"`
	XAI         []consoleModelItem            `json:"xai"`
	Hive        []consoleModelItem            `json:"hive"`
	Vertex      []consoleModelItem            `json:"vertex"`
	TokenHarbor []consoleModelItem            `json:"tokenharbor"`
	Status      map[string]consoleModelStatus `json:"status"`
}

func (r modelResponse) lists() map[string][]consoleModelItem {
	return map[string][]consoleModelItem{"codex": r.Codex, "claude": r.Claude, "xai": r.XAI, "coral": r.Coral, "hive": r.Hive, "tokenharbor": r.TokenHarbor, "vertex": r.Vertex}
}

func caseConsoleModelsConcurrent(t *testing.T) {
	testHome(t)
	_, _, c, h := writeConsole(t)
	cliRouteInstall(t, cliRoutePATH(t, false))
	c.agy = fakeAgyBoundary(t, secretsDir()).slot
	httpStarted, cliStarted := make(chan struct{}), make(chan struct{})
	var httpOnce, cliOnce sync.Once
	c.models = func(ctx context.Context, _, provider string) (consoleModelList, error) {
		if provider != "codex" {
			return consoleModelList{}, nil
		}
		httpOnce.Do(func() { close(httpStarted) })
		select {
		case <-cliStarted:
		case <-ctx.Done():
			return consoleModelList{}, ctx.Err()
		}
		return consoleModelList{IDs: []string{"concurrent-http"}, Catalog: map[string]int{"concurrent-http": 128000}}, nil
	}
	c.modelAgent = func(ctx context.Context, _ string, _, _ []string) (io.WriteCloser, io.ReadCloser, func() error, error) {
		cliOnce.Do(func() { close(cliStarted) })
		select {
		case <-httpStarted:
		case <-ctx.Done():
			return nil, nil, nil, ctx.Err()
		}
		return cliConsoleACP(t, false)
	}
	var raw map[string]json.RawMessage
	designOK(t, json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings/models")), &raw))
	var status map[string]consoleModelStatus
	designOK(t, json.Unmarshal(raw["status"], &status))
	if !status["codex"].OK || !status["agy"].OK {
		t.Fatalf("concurrent provider lookups failed: %+v", status)
	}
	var codexItems, agyItems []consoleModelItem
	designOK(t, json.Unmarshal(raw["codex"], &codexItems))
	designOK(t, json.Unmarshal(raw["agy"], &agyItems))
	foundHTTP, foundCLI := false, false
	for _, item := range codexItems {
		if item.ID == "concurrent-http" && item.Listed && item.ProviderTokens == 128000 {
			foundHTTP = true
		}
	}
	for _, item := range agyItems {
		if item.ID == "gemini-4-carbon" && item.Listed {
			foundCLI = true
		}
	}
	if !foundHTTP || !foundCLI {
		t.Fatalf("missing concurrent lookup results: codex=%+v agy=%+v", codexItems, agyItems)
	}
}

func caseConsoleModelsExpiredRetry(t *testing.T) {
	testHome(t)
	cliRoutePATH(t, false)
	_, _, c, h := writeConsole(t)
	path := authPath("codex")
	writeTestFile(t, path, `{"provider":"codex","access_token":"expired-access","refresh_token":"r","account_id":"acct","expires_at":"2020-01-01T00:00:00Z"}`)
	c.wakeEngine = func(string, string) {
		t.Error("unexpected engine wake when fresh token already existed")
	}
	var attempts atomic.Int32
	c.models = func(_ context.Context, _, provider string) (consoleModelList, error) {
		if provider != "codex" {
			return consoleModelList{}, nil
		}
		if attempts.Add(1) == 1 {
			writeTestFile(t, path, `{"provider":"codex","access_token":"fresh-access","refresh_token":"r","account_id":"acct","expires_at":"2099-01-01T00:00:00Z"}`)
			return consoleModelList{}, codex.ErrTokenExpired
		}
		return consoleModelList{IDs: []string{"after-refresh"}, Catalog: map[string]int{"after-refresh": 256000}}, nil
	}
	got := readModelResponse(t, h)
	if attempts.Load() != 2 || !got.Status["codex"].OK {
		t.Fatalf("expired token did not retry immediately: attempts=%d status=%+v", attempts.Load(), got.Status["codex"])
	}
	found := false
	for _, item := range got.Codex {
		if item.ID == "after-refresh" && item.Listed && item.ProviderTokens == 256000 {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing retried codex model: %+v", got.Codex)
	}
}
