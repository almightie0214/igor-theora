package provider_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestSessionAccountPin(t *testing.T) {
	home := accountHome(t, false)
	blocked := ""
	var calls []string
	role := loadImplementer(t, home, newStore(), func(r *http.Request) *http.Response {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		calls = append(calls, key)
		if key == blocked {
			return reply(404, `{"error":{"code":"model_not_found"}}`)
		}
		return reply(200, completed)
	})
	req := codex.Request{RunID: "session"}
	send := func(r codex.Request, want ...string) codex.Destination {
		t.Helper()
		calls = nil
		resp, err := role.Complete(t.Context(), r)
		if err != nil || !slices.Equal(calls, want) {
			t.Fatal(resp, err, calls, want)
		}
		return codex.Destination{Provider: resp.Provider, Model: resp.Model, Account: resp.Account}
	}
	req.Preferred = send(req, "A")
	blocked = "A"
	req.Preferred = send(req, "A", "B")
	blocked = ""
	send(req, "B")
	send(codex.Request{RunID: "another"}, "A")
	blocked = "B"
	send(req, "B", "A")
}

func captureRole(t *testing.T, name, model string, oauth bool, capture func(*http.Request, []byte)) *provider.Role {
	t.Helper()
	home := testdir.Home(t)
	list := fmt.Sprintf(`[{"provider":%q,"model":%q,"effort":"high"}]`, name, model)
	put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s}}`, list))
	auth := fmt.Sprintf(`{"provider":%q,"api_key":"fixture"}`, name)
	if oauth {
		auth = fmt.Sprintf(`{"provider":%q,"access_token":"fixture","refresh_token":"unused","expires_at":%q,"account_id":"test"}`, name, time.Now().Add(time.Hour).Format(time.RFC3339))
	}
	put(t, profileHome(), "secrets/"+name+"-auth.json", auth)
	db := newStore()
	if err := db.SaveModels(t.Context(), name, map[string]codex.Model{model: {Window: 1000}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return loadImplementer(t, home, db, func(r *http.Request) *http.Response {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		capture(r, raw)
		if name == "claude" {
			return reply(200, "event: message_start\ndata: "+`{"message":{"usage":{"input_tokens":50,"cache_read_input_tokens":40,"cache_creation_input_tokens":10,"cache_creation":{"ephemeral_5m_input_tokens":3,"ephemeral_1h_input_tokens":7}}}}`+"\n\n"+claudeCompleted)
		}
		return reply(200, "data: "+`{"type":"response.completed","response":{"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":40,"cache_write_tokens":10}}}}`+"\n\n")
	})
}
func userItem(text string) codex.Item { return codex.Item{Kind: "message", Role: "user", Text: text} }
func fields(t *testing.T, raw []byte) map[string]json.RawMessage {
	t.Helper()
	var data map[string]json.RawMessage
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCacheWirePrefix(t *testing.T) {
	for _, name := range []string{"claude", "codex"} {
		t.Run(name, func(t *testing.T) {
			var body map[string]json.RawMessage
			role := captureRole(t, name, "gpt-5.6", false, func(_ *http.Request, raw []byte) { body = fields(t, raw) })
			req := codex.Request{RunID: "stable", Instructions: "contract", Items: []codex.Item{userItem("head"), userItem("memory")}, LongCache: []int{0, 1}}
			send := func() map[string]json.RawMessage {
				t.Helper()
				res, err := role.Complete(t.Context(), req)
				if err != nil {
					t.Fatal(err)
				}
				checkWireUsage(t, res, name)
				return body
			}
			before := send()
			req.Items = append(req.Items, codex.Item{Kind: "message", Role: "assistant", Text: "tail"})
			after := send()
			field := "input"
			if name == "claude" {
				field = "messages"
				checkClaudeTTL(t, after[field])
				if bytes.Contains(after["system"], []byte("cache_control")) || !bytes.Contains(after["thinking"], []byte("drop_block")) {
					t.Fatal(after)
				}
			} else if len(before["prompt_cache_key"]) < 3 || !bytes.Equal(before["prompt_cache_key"], after["prompt_cache_key"]) || string(after["prompt_cache_options"]) != `{"ttl":"12h"}` {
				t.Fatal(after)
			}
			checkPrefix(t, field, before[field], after[field])
		})
	}
}

func checkClaudeTTL(t *testing.T, raw json.RawMessage) {
	t.Helper()
	var messages []struct {
		Content []struct {
			Text  string
			Cache struct{ TTL string } `json:"cache_control"`
		}
	}
	if err := json.Unmarshal(raw, &messages); err != nil {
		t.Fatal(err)
	}
	marks := make(map[string]string)
	for _, msg := range messages {
		for _, block := range msg.Content {
			marks[block.Text] = block.Cache.TTL
		}
	}
	if !maps.Equal(marks, map[string]string{"head": "1h", "memory": "1h", "tail": "5m"}) {
		t.Fatal(marks)
	}
}
func checkPrefix(t *testing.T, field string, before, after json.RawMessage) {
	t.Helper()
	var head, next []json.RawMessage
	if err := json.Unmarshal(before, &head); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(after, &next); err != nil {
		t.Fatal(err)
	}
	if len(head) == 0 || len(next) <= len(head) || !slices.EqualFunc(head, next[:len(head)], slices.Equal[json.RawMessage]) {
		t.Fatalf("changed cache prefix: %s -> %s", before, after)
	}
	if field == "input" {
		for i, item := range next {
			if bytes.Contains(item, []byte("prompt_cache_breakpoint")) != (i < len(head)) {
				t.Fatal("wrong cache boundary", string(item))
			}
		}
	}
}

func TestCacheEndpoints(t *testing.T) {
	for _, tc := range []struct {
		name, model string
		oauth       bool
		retention   string
	}{
		{"codex", "gpt-5.5", false, `"24h"`}, {"codex", "gpt-4o", false, ""}, {"codex", "gpt-6.2-sol", true, ""},
		{"coral", "gpt-6.2-sol", false, ""}, {"tokenharbor", "gpt-6.2-sol", false, ""}, {"xai", "grok", true, ""},
	} {
		t.Run(tc.name+tc.model, func(t *testing.T) {
			var first string
			role := captureRole(t, tc.name, tc.model, tc.oauth, func(r *http.Request, raw []byte) {
				b := fields(t, raw)
				var wantOptions string
				if tc.name == "coral" {
					wantOptions = `{"ttl":"30m"}`
				}
				if string(b["prompt_cache_retention"]) != tc.retention || string(b["prompt_cache_options"]) != wantOptions || bytes.Contains(raw, []byte("prompt_cache_breakpoint")) {
					t.Fatal(string(raw))
				}
				key := string(b["prompt_cache_key"])
				if key == "" || first != "" && key != first {
					t.Fatal("cache key", key, first)
				}
				first = key
				if tc.name == "xai" && fmt.Sprintf("%q", r.Header.Get("x-grok-conv-id")) != key {
					t.Fatal("wrong xAI conversation header")
				}
			})
			for _, text := range []string{"before", "memory", "memo"} {
				if _, err := role.Complete(t.Context(), codex.Request{RunID: "same", Items: []codex.Item{userItem(text)}, LongCache: []int{0}}); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func checkWireUsage(t *testing.T, r codex.Response, provider string) {
	t.Helper()
	if r.Provider != provider || r.Model != "gpt-5.6" || r.Account != provider {
		t.Fatal("wrong source", r)
	}
	u := r.Usage
	if u.Input != 100 || u.CachedInput != 40 || u.CacheWrite != 10 || !u.Known.Input || !u.Known.CachedInput || !u.Known.CacheWrite {
		t.Fatal("wrong usage", u)
	}
	if provider == "claude" && (u.CacheWrite5m != 3 || u.CacheWrite1h != 7) {
		t.Fatal("wrong cache write tiers", u)
	}
}
