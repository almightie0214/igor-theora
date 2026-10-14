package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestFileProviderKeepsReasoningOnModelSwitch(t *testing.T) {
	t.Parallel()
	var p *fileProvider
	srv := reasoningServer(t, &p)
	defer srv.Close()
	p = newAccountProvider(t, "codex", srv.URL)
	req := reasoningRequest("codex", "model-key", "run")
	req.Items = []codex.Item{req.Items[0], req.Items[2]}
	assertReasoningRequest(t, p, req, "codex", false)
	req = reasoningRequest("codex", "model-key", "run")
	assertReasoningRequest(t, p, req, "codex", true)
	req.Model = "another-model"
	assertReasoningRequest(t, p, req, "codex", true)
	cache := readStateFile(t, p.statePath).CacheKeys["model-key"]
	if cache.Model != req.Model || cache.Accounts["codex"] != "codex" || len(cache.SwitchedProviders) != 0 {
		t.Fatal(cache)
	}
	// An old record without model cannot establish who made encrypted input.
	p.state.CacheKeys["old-key"] = accountCache{Account: "codex", At: p.now()}
	req.CacheKey = "old-key"
	assertReasoningRequest(t, p, req, "codex", false)
	// A fresh Claude request removes Responses reasoning but keeps its own blocks.
	foreign := codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","encrypted_content":"foreign"}`)}
	thinking := codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"thinking","thinking":"own","signature":"test"}`)}
	redacted := codex.Item{Kind: "reasoning", Raw: json.RawMessage(`{"type":"redacted_thinking","data":"own"}`)}
	sent := p.accountRequest("claude", codex.Request{Provider: "claude", Model: "claude-test", CacheKey: "fresh", Items: []codex.Item{foreign, thinking, redacted}})
	if len(sent.Items) != 2 || string(sent.Items[0].Raw) != string(thinking.Raw) || string(sent.Items[1].Raw) != string(redacted.Raw) {
		t.Fatal(sent.Items)
	}
	p = newAccountProvider(t, "claude", srv.URL)
	claudeReq := reasoningRequest("claude", "actual-claude", "run")
	claudeReq.Items = append(claudeReq.Items, foreign, redacted)
	actual, err := p.Complete(context.Background(), claudeReq)
	if err != nil || len(actual.Items) != 1 {
		t.Fatal(actual, err)
	}
	body := actual.Items[0].Text
	if strings.Contains(body, "foreign") || !strings.Contains(body, "opaque-test-block") || !strings.Contains(body, "redacted_thinking") {
		t.Fatal(body)
	}
	// Untouched Responses requests keep their own items, including xAI.
	seed := codex.Request{Provider: "xai", Model: "grok", CacheKey: "xai-fresh"}
	_ = p.accountRequest("xai", seed)
	seed.Items = []codex.Item{reasoningRequest("xai", "", "").Items[1]}
	if sent := p.accountRequest("xai", seed); len(sent.Items) != 1 {
		t.Fatal(sent)
	}
	if _, err := p.Complete(context.Background(), codex.Request{Provider: "unknown"}); err == nil {
		t.Fatal("missing provider accepted")
	}
}
