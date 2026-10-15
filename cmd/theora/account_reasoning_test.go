package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
)

func TestFileProviderDropsReasoningAfterSwitch(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"codex", "xai", "claude"} {
		t.Run(name, func(t *testing.T) {
			checkReasoningOrder(t, name)
			checkReasoningRestart(t, name)
			for _, reason := range []string{"quota", "rejected"} {
				t.Run(reason, func(t *testing.T) { checkReasoningFailure(t, name, reason) })
			}
		})
	}
}

// Echo the selected account and the actual encoded input, not just a prepared
// request. A mutex check ensures persistence does not wrap the network I/O.
func reasoningServer(t *testing.T, current **fileProvider) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := *current
		if !p.mu.TryLock() {
			t.Error("provider mutex held across request")
		} else {
			p.mu.Unlock()
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		fmt.Fprintf(w, "%s\n%s", r.Header.Get("Authorization"), body)
	}))
}

func reasoningRequest(name, key, run string) codex.Request {
	raw := json.RawMessage(`{"type":"reasoning","encrypted_content":"opaque-test-block"}`)
	if name == "xai" {
		raw = json.RawMessage(`{"type":"reasoning","id":"rs_01234567-89ab-cdef-0123-456789abcdef","status":"completed","summary":[],"encrypted_content":"opaque-test-block"}`)
	}
	if name == "claude" {
		raw = json.RawMessage(`{"type":"thinking","thinking":"opaque-test-block","signature":"fake-signature"}`)
	}
	return codex.Request{Provider: name, Model: "fake-model", CacheKey: key, RunID: run, Items: []codex.Item{
		{Kind: "message", Role: "user", Text: "question"},
		{Kind: "reasoning", Raw: raw},
		{Kind: "message", Role: "assistant", Text: "answer"},
		{Kind: "reasoning", Raw: append(json.RawMessage(nil), raw...)},
	}}
}

func assertReasoningRequest(t *testing.T, p *fileProvider, req codex.Request, account string, want bool) {
	before, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	items := append([]codex.Item(nil), req.Items...)
	result, err := p.Complete(context.Background(), req)
	if err != nil || result.Status != "completed" || len(result.Items) != 1 {
		t.Fatal("request failed", result, err)
	}
	text := result.Items[0].Text
	if !strings.HasPrefix(text, "Bearer "+account+"-access\n") {
		t.Fatal("wrong account", text)
	}
	if got := strings.Count(text, "opaque-test-block"); got != boolCount(want)*2 {
		t.Fatalf("reasoning count %d, want %d: %s", got, boolCount(want)*2, text)
	}
	if !strings.Contains(text, "question") || !strings.Contains(text, "answer") {
		t.Fatal("filter removed non-reasoning input", text)
	}
	after, err := json.Marshal(req)
	if err != nil || string(before) != string(after) || !reflect.DeepEqual(items, req.Items) {
		t.Fatal("request or backing items changed", req, err)
	}
}

func checkReasoningOrder(t *testing.T, name string) {
	var p *fileProvider
	srv := reasoningServer(t, &p)
	defer srv.Close()
	p = newAccountProvider(t, name, srv.URL)
	stamp := p.now()
	// Seed both keys without reasoning. The second key stays on A while the
	// first key changes A -> B -> A and must never regain its reasoning.
	for _, key := range []string{"changed-key", "other-key", "fallback-run"} {
		req := reasoningRequest(name, key, "different-run")
		if key == "fallback-run" {
			req.CacheKey, req.RunID = "", key
		}
		req.Items = []codex.Item{req.Items[0], req.Items[2]}
		assertReasoningRequest(t, p, req, name, false)
	}
	assertReasoningRequest(t, p, reasoningRequest(name, "changed-key", "round-two"), name, true)
	writeProviderOrder(t, p, fmt.Sprintf(`{"%s":["%s-2","%s"]}`, name, name, name), stamp)
	assertReasoningRequest(t, p, reasoningRequest(name, "changed-key", "round-three"), name+"-2", name == "claude")
	assertReasoningRequest(t, p, reasoningRequest(name, "", "fallback-run"), name+"-2", name == "claude")
	writeProviderOrder(t, p, fmt.Sprintf(`{"%s":["%s","%s-2"]}`, name, name, name), stamp.Add(time.Hour))
	assertReasoningRequest(t, p, reasoningRequest(name, "changed-key", "round-four"), name, name == "claude")
	assertReasoningRequest(t, p, reasoningRequest(name, "other-key", "round-five"), name, true)
	assertReasoningRequest(t, p, reasoningRequest(name, "", "fallback-run"), name, name == "claude")
	state := readStateFile(t, p.statePath)
	if len(state.Accounts) != 1 || state.Accounts[name].State != "active" {
		t.Fatal("previous priority account still active", state.Accounts)
	}
	if !slices.Contains(state.CacheKeys["changed-key"].SwitchedProviders, name) || !slices.Contains(state.CacheKeys["fallback-run"].SwitchedProviders, name) || len(state.CacheKeys["other-key"].SwitchedProviders) != 0 {
		t.Fatal("cache keys not isolated", state.CacheKeys)
	}
}

func checkReasoningRestart(t *testing.T, name string) {
	var p *fileProvider
	srv := reasoningServer(t, &p)
	defer srv.Close()
	p = newAccountProvider(t, name, srv.URL)
	// The saved account differs from the first priority account after restart.
	p.mu.Lock()
	p.state.CacheKeys = map[string]accountCache{
		"mismatch":  {Account: name + "-2", Model: "fake-model", At: p.now()},
		"switched":  {Account: name, Model: "fake-model", Switched: true, At: p.now()},
		"unchanged": {Account: name, Model: "fake-model", At: p.now()},
	}
	p.saveAccountState()
	p.mu.Unlock()
	project := filepath.Dir(filepath.Dir(p.dir))
	now := p.now
	p = newFileProviderAt(project, nil, now)
	connectReasoningClient(t, p, name, srv.URL)
	for _, key := range []string{"mismatch", "switched", "missing", "unchanged"} {
		assertReasoningRequest(t, p, reasoningRequest(name, key, "new-run"), name, name == "claude" || key == "unchanged")
	}
	req := reasoningRequest(name, "new-first", "first-run")
	req.Items = []codex.Item{req.Items[0], req.Items[2]}
	assertReasoningRequest(t, p, req, name, false)
	state := readStateFile(t, p.statePath)
	for _, key := range []string{"mismatch", "switched", "missing", "unchanged", "new-first"} {
		cache := state.CacheKeys[key]
		want := key == "mismatch" || key == "switched" || key == "missing"
		if cache.Account != name || cache.Accounts[name] != name || slices.Contains(cache.SwitchedProviders, name) != want || !cache.At.Equal(now()) {
			t.Fatalf("cache %s = %+v, want account %s switched %v", key, cache, name, want)
		}
	}
}

func checkReasoningFailure(t *testing.T, name, reason string) {
	failing := false
	var calls []string
	var p *fileProvider
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if failing && key == name {
			if reason == "quota" {
				writeFullWindow(w, name, p.now().Add(10*time.Minute))
				w.WriteHeader(429)
				fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
			} else {
				w.WriteHeader(400)
				fmt.Fprint(w, "A rejected")
			}
			return
		}
		body, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "%s\n%s", r.Header.Get("Authorization"), body)
	}))
	defer srv.Close()
	p = newAccountProvider(t, name, srv.URL)
	for _, key := range []string{name, name + "-2"} {
		switchClient(p, key, srv.URL, func(r io.Reader) (codex.Response, error) {
			data, err := io.ReadAll(r)
			return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "text", Text: string(data)}}}, err
		})
	}
	for _, key := range []string{"changed-key", "other-key"} {
		req := reasoningRequest(name, key, "seed")
		req.Items = []codex.Item{req.Items[0], req.Items[2]}
		assertReasoningRequest(t, p, req, name, false)
	}
	failing = true
	assertReasoningRequest(t, p, reasoningRequest(name, "changed-key", "switch"), name+"-2", name == "claude")
	state := readStateFile(t, p.statePath)
	// A usage stop never writes accounts.state (§17.39-3).
	if wantState := map[string]string{"quota": "", "rejected": "rejected"}[reason]; state.Accounts[name].State != wantState || state.CacheKeys["changed-key"].Accounts[name] != name+"-2" || !slices.Contains(state.CacheKeys["changed-key"].SwitchedProviders, name) || len(state.CacheKeys["other-key"].SwitchedProviders) != 0 {
		t.Fatal("actual switch did not isolate cache keys", state)
	}
	assertReasoningRequest(t, p, reasoningRequest(name, "changed-key", "later"), name+"-2", name == "claude")
	// When A can be used again, the changed key still omits reasoning while
	// the independent key has never switched and must retain its input.
	failing = false
	if reason == "quota" {
		until := p.now().Add(10 * time.Minute)
		p.now = func() time.Time { return until }
	} else {
		project := filepath.Dir(filepath.Dir(p.dir))
		p = newFileProviderAt(project, nil, p.now)
		connectReasoningClient(t, p, name, srv.URL)
	}
	assertReasoningRequest(t, p, reasoningRequest(name, "changed-key", "back"), name, name == "claude")
	assertReasoningRequest(t, p, reasoningRequest(name, "other-key", "other"), name, true)
	if len(calls) < 6 {
		t.Fatal("actual switch was not exercised", calls)
	}
}

func connectReasoningClient(t *testing.T, p *fileProvider, name, endpoint string) {
	file := p.files[name]
	if _, err := p.loadClient(name, file); err != nil {
		t.Fatal(err)
	}
	file.checked = p.now()
	opts := codex.CodexOptions(file.auth)
	switch name {
	case "xai":
		opts = codex.XAIOptions()
	case "claude":
		opts = claude.Options(file.auth)
	}
	opts.URL, opts.Now, opts.QuotaURL = endpoint+"/model", p.now, ""
	opts.Decode = func(r io.Reader, _ codex.StreamObserver) (codex.Response, error) {
		data, err := io.ReadAll(r)
		return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "text", Text: string(data)}}}, err
	}
	file.current = codex.NewClient(file.auth, opts)
}

// writeFullWindow sets one provider window at 100% on a response. xAI headers
// carry no reset, so its window is never judged and the stop is transient.
func writeFullWindow(w http.ResponseWriter, name string, reset time.Time) {
	stamp := fmt.Sprint(reset.Unix())
	header := map[string]map[string]string{
		"codex":  {"x-codex-primary-used-percent": "100", "x-codex-primary-window-minutes": "300", "x-codex-primary-reset-at": stamp},
		"claude": {"anthropic-ratelimit-unified-5h-utilization": "1.0", "anthropic-ratelimit-unified-5h-reset": stamp},
		"xai":    {"x-ratelimit-limit-tokens": "100", "x-ratelimit-remaining-tokens": "0"},
	}[strings.Split(name, "-")[0]]
	for key, value := range header {
		w.Header().Set(key, value)
	}
}
