package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func mixedReasoningItems() []codex.Item {
	return []codex.Item{
		{Kind: "message", Role: "user", Text: "question"},
		{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","id":"rs_0123456789abcdef0123456789abcdef0123456789abcdef0123","content":[],"summary":[],"encrypted_content":"codex-block"}`)},
		{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","id":"rs_01234567-89ab-cdef-0123-456789abcdef","status":"completed","summary":[],"encrypted_content":"xai-block"}`)},
		{Kind: "reasoning", Raw: json.RawMessage(`{"type":"thinking","thinking":"claude-block","signature":"signature"}`)},
		{Kind: "reasoning", Raw: json.RawMessage(`{"type":"redacted_thinking","data":"redacted-block"}`)},
		{Kind: "message", Role: "assistant", Text: "answer"},
		{Kind: "function_call", CallID: "call_test", Name: "lookup", Arguments: `{"query":"call-argument"}`},
		{Kind: "function_call_output", CallID: "call_test", Output: "call-result"},
	}
}

func TestReasoningOwner(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile(filepath.Join("..", "..", "core", "agent", "compaction_run.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), fmt.Sprintf("const CheckpointInstructions = %q", checkpointInstructions)) {
		t.Fatal("checkpoint request discriminator differs from agent")
	}
	owners := []string{"codex", "xai", "claude", "claude"}
	for i, item := range mixedReasoningItems()[1:5] {
		if got := reasoningOwner(item.Raw); got != owners[i] {
			t.Fatalf("owner of %s = %q, want %q", item.Raw, got, owners[i])
		}
	}
	for _, tc := range []struct{ raw, want string }{
		{`{`, ""}, {`null`, ""}, {`[]`, ""}, {`"thinking"`, ""}, {`{}`, ""},
		{`{"type":4}`, ""}, {`{"type":"message"}`, ""},
		{`{"type":"reasoning"}`, "codex"},
		{`{"type":"reasoning","id":4}`, "codex"},
		{`{"type":"thinking","id":4}`, "claude"},
		{`{"type":"reasoning","id":"rs_01234567-89ab-cdef-0123-456789abcdeF"}`, "codex"},
		{`{"type":"reasoning","id":"rs_01234567-89ab-cdef-0123-456789abcdef-extra"}`, "codex"},
		{`{"type":"reasoning","id":"rs_0123456789ab-cdef-0123-456789abcdef"}`, "codex"},
	} {
		if got := reasoningOwner(json.RawMessage(tc.raw)); got != tc.want {
			t.Fatalf("owner of %s = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func newMixedProvider(t *testing.T, endpoint string) *fileProvider {
	p := newChainProvider(t, endpoint)
	path := filepath.Join(p.dir, accountFileName("claude", 1, ".json"))
	writeProviderLogin(t, path, "claude", "claude", p.now().Add(24*time.Hour), p.now())
	if _, err := p.client(context.Background(), "claude"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"codex", "xai", "claude"} {
		connectReasoningClient(t, p, name, endpoint)
	}
	switchClient(p, "codex-2", endpoint, func(r io.Reader) (codex.Response, error) {
		data, err := io.ReadAll(r)
		return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "text", Text: string(data)}}}, err
	})
	return p
}

func assertMixedRequest(t *testing.T, p *fileProvider, req codex.Request, account, owner string) {
	before, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	items := append([]codex.Item(nil), req.Items...)
	result, err := p.Complete(context.Background(), req)
	if err != nil || result.Status != "completed" || len(result.Items) != 1 {
		t.Fatal(result, err)
	}
	text := result.Items[0].Text
	if !strings.HasPrefix(text, "Bearer "+account+"-access\n") {
		t.Fatal("wrong account", text)
	}
	for marker, source := range map[string]string{"codex-block": "codex", "xai-block": "xai", "claude-block": "claude", "redacted-block": "claude"} {
		if strings.Contains(text, marker) != (source == owner) {
			t.Fatalf("%s reasoning sent to %s: %s", source, req.Provider, text)
		}
	}
	for _, marker := range []string{"question", "answer", "lookup", "call_test", "call-argument", "call-result"} {
		if !strings.Contains(text, marker) {
			t.Fatal("non-reasoning item removed", marker, text)
		}
	}
	after, err := json.Marshal(req)
	if err != nil || string(before) != string(after) || !reflect.DeepEqual(items, req.Items) {
		t.Fatal("request or its backing items changed", req, err)
	}
}

func seedReasoningAccounts(t *testing.T, p *fileProvider, key string) {
	for _, name := range []string{"codex", "xai", "claude"} {
		req := reasoningRequest(name, key, "seed")
		req.Items = []codex.Item{req.Items[0], req.Items[2]}
		assertReasoningRequest(t, p, req, name, false)
	}
}

func assertCacheProviders(t *testing.T, p *fileProvider, key string, accounts map[string]string, switched []string) {
	cache := readStateFile(t, p.statePath).CacheKeys[key]
	if !reflect.DeepEqual(cache.Accounts, accounts) || !reflect.DeepEqual(cache.SwitchedProviders, switched) {
		t.Fatal("unexpected provider cache", cache)
	}
	if !reflect.DeepEqual(p.state.CacheKeys[key], cache) {
		t.Fatal("memory and disk disagree", p.state.CacheKeys[key], cache)
	}
	data, err := os.ReadFile(p.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"switched":`) {
		t.Fatal("old switched key written", string(data))
	}
}

func TestFileProviderKeepsOwnReasoning(t *testing.T) {
	t.Parallel()
	var p *fileProvider
	srv := reasoningServer(t, &p)
	defer srv.Close()
	p = newMixedProvider(t, srv.URL)
	// Establish each provider's account with its initial reasoning-free request.
	seedReasoningAccounts(t, p, "shared")
	items := mixedReasoningItems()
	for _, target := range []codex.Target{{Provider: "codex", Model: "A"}, {Provider: "claude", Model: "C"}, {Provider: "codex", Model: "A"}, {Provider: "codex", Model: "B"}, {Provider: "xai", Model: "X"}} {
		req := codex.Request{Provider: target.Provider, Model: target.Model, CacheKey: "shared", Items: items}
		assertMixedRequest(t, p, req, target.Provider, target.Provider)
	}
	assertCacheProviders(t, p, "shared", map[string]string{"codex": "codex", "claude": "claude", "xai": "xai"}, []string{})
}

func TestFileProviderAccountSwitchPerProvider(t *testing.T) {
	t.Parallel()
	var p *fileProvider
	srv := reasoningServer(t, &p)
	defer srv.Close()
	p = newMixedProvider(t, srv.URL)
	seedReasoningAccounts(t, p, "shared")
	req := codex.Request{Provider: "codex", Model: "A", CacheKey: "shared", Items: mixedReasoningItems()}
	assertMixedRequest(t, p, req, "codex", "codex")
	writeProviderOrder(t, p, `{"codex":["codex-2","codex"]}`, p.now())
	before := readStateFile(t, p.statePath).CacheKeys["shared"]
	delta := req
	delta.Model, delta.Instructions = "delta-model", checkpointInstructions
	assertMixedRequest(t, p, delta, "codex-2", "codex")
	if !reflect.DeepEqual(before, readStateFile(t, p.statePath).CacheKeys["shared"]) {
		t.Fatal("compaction delta changed an existing cache record")
	}
	assertMixedRequest(t, p, req, "codex-2", "")
	assertMixedRequest(t, p, req, "codex-2", "")
	for _, name := range []string{"xai", "claude"} {
		req.Provider = name
		assertMixedRequest(t, p, req, name, name)
	}
	assertCacheProviders(t, p, "shared", map[string]string{"codex": "codex-2", "claude": "claude", "xai": "xai"}, []string{"codex"})
	t.Run("delta-first", checkReasoningDeltaFirst)
	t.Run("other-provider-first", checkReasoningOtherFirst)
}

func checkReasoningDeltaFirst(t *testing.T) {
	var p *fileProvider
	srv := reasoningServer(t, &p)
	defer srv.Close()
	p = newMixedProvider(t, srv.URL)
	writeProviderOrder(t, p, `{"codex":["codex-2","codex"]}`, p.now())
	req := reasoningRequest("codex", "expired", "delta")
	req.Instructions = checkpointInstructions
	req.Items = []codex.Item{req.Items[0], req.Items[2]}
	assertReasoningRequest(t, p, req, "codex-2", false)
	if _, found := readStateFile(t, p.statePath).CacheKeys["expired"]; found {
		t.Fatal("compaction delta established an account record")
	}
	req = reasoningRequest("codex", "expired", "main")
	assertReasoningRequest(t, p, req, "codex-2", false)
	assertCacheProviders(t, p, "expired", map[string]string{"codex": "codex-2"}, []string{"codex"})
}

func checkReasoningOtherFirst(t *testing.T) {
	var p *fileProvider
	srv := reasoningServer(t, &p)
	defer srv.Close()
	p = newMixedProvider(t, srv.URL)
	req := reasoningRequest("codex", "expired", "main")
	req.Provider = "claude"
	assertReasoningRequest(t, p, req, "claude", false)
	delta := req
	delta.Provider, delta.Instructions = "codex", checkpointInstructions
	delta.Items = []codex.Item{req.Items[0], req.Items[2]}
	assertReasoningRequest(t, p, delta, "codex", false)
	assertCacheProviders(t, p, "expired", map[string]string{"claude": "claude"}, []string{})
	req.Provider = "codex"
	assertReasoningRequest(t, p, req, "codex", false)
	assertCacheProviders(t, p, "expired", map[string]string{"claude": "claude", "codex": "codex"}, []string{"codex"})
}

func TestFileProviderOldCacheRecord(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, fields string
		keep         bool
	}{
		{"switched", `"switched":true,`, false},
		{"unchanged", `"switched":false,"model":"A",`, true},
		{"no-model", `"switched":false,`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var p *fileProvider
			srv := reasoningServer(t, &p)
			defer srv.Close()
			p = newMixedProvider(t, srv.URL)
			writeTestFile(t, p.statePath, fmt.Sprintf(`{"accounts":{},"cache_keys":{"old":{%s"account":"codex","at":%q}}}`, tc.fields, p.now().Format(time.RFC3339)))
			p.resetAccountState()
			assertReasoningRequest(t, p, reasoningRequest("codex", "old", "run"), "codex", tc.keep)
			accounts := map[string]string{"codex": "codex"}
			switched := []string{}
			if !tc.keep {
				switched = []string{"codex"}
				if tc.name == "switched" {
					switched = []string{"codex", "xai"}
				}
			}
			assertCacheProviders(t, p, "old", accounts, switched)
			if tc.name == "switched" {
				for _, name := range []string{"codex", "xai"} {
					assertMixedRequest(t, p, codex.Request{Provider: name, Model: "A", CacheKey: "old", Items: mixedReasoningItems()}, name, "")
				}
			}
			if !tc.keep {
				assertReasoningRequest(t, p, reasoningRequest("xai", "old", "run"), "xai", false)
				accounts["xai"] = "xai"
				assertCacheProviders(t, p, "old", accounts, []string{"codex", "xai"})
			}
		})
	}
}
