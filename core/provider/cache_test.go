package provider_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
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
	role := loadImplementer(t, home, openStore(t, home), func(r *http.Request) *http.Response {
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
	db := openStore(t, home)
	if err := db.SaveModels(t.Context(), name, map[string]int{model: 1000}, time.Now()); err != nil {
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
			var body []byte
			role := captureRole(t, name, "gpt-5.6", false, func(_ *http.Request, raw []byte) { body = raw })
			req := codex.Request{RunID: "stable", Instructions: "contract", Items: []codex.Item{userItem("head")}, LongCache: []int{0},
				Tools: []codex.ToolSpec{{Name: "read", Description: "read files", Parameters: json.RawMessage(`{"type":"object"}`)}}}
			send := func(req codex.Request) []byte {
				t.Helper()
				res, err := role.Complete(t.Context(), req)
				if err != nil {
					t.Fatal(err)
				}
				checkWireUsage(t, res, name)
				return body
			}
			head := send(req)
			req.Items = append(req.Items, codex.Item{Kind: "message", Role: "assistant", Text: "old"}, userItem("next"))
			next := send(req)
			memo := req
			memo.Items = append(slices.Clone(req.Items), userItem("memo"))
			withMemo := send(memo)
			compacted := req
			compacted.Items = []codex.Item{userItem("head"), userItem("memory"), userItem("tail")}
			compacted.LongCache = []int{0, 1}
			bodies := [][]byte{head, next, withMemo, send(compacted)}
			if name == "claude" {
				checkClaudeBodies(t, bodies)
				// Keep the previous tail's marker fixed and start a new message on the next turn.
				req.LongCache = []int{0, 2}
				next = send(req)
				req.Items = append(req.Items, codex.Item{Kind: "message", Role: "assistant", Text: "answer"})
				checkWirePrefix(t, "messages", head, next, send(req))
			} else {
				checkOpenAIBodies(t, bodies)
				checkWirePrefix(t, "input", head, next, withMemo)
			}
		})
	}
}

func checkWirePrefix(t *testing.T, field string, bodies ...[]byte) {
	t.Helper()
	var previous []json.RawMessage
	for i, body := range bodies {
		var items []json.RawMessage
		if err := json.Unmarshal(fields(t, body)[field], &items); err != nil {
			t.Fatal(err)
		}
		if len(items) <= len(previous) {
			t.Fatalf("request %d: %s did not grow beyond %d items", i+1, field, len(previous))
		}
		for j, item := range previous {
			if !bytes.Equal(item, items[j]) {
				t.Fatalf("request %d: %s[%d] changed from %s to %s", i+1, field, j, item, items[j])
			}
		}
		previous = items
	}
}

func checkClaudeBodies(t *testing.T, bodies [][]byte) {
	t.Helper()
	for i, raw := range bodies {
		body := fields(t, raw)
		var messages []struct {
			Content []struct {
				Text  string
				Cache struct{ TTL string } `json:"cache_control"`
			}
		}
		if err := json.Unmarshal(body["messages"], &messages); err != nil {
			t.Fatal(err)
		}
		marks := map[string]string{}
		for _, m := range messages {
			for _, b := range m.Content {
				if b.Cache.TTL != "" {
					marks[b.Text] = b.Cache.TTL
				}
			}
		}
		want := []map[string]string{{"head": "1h"}, {"head": "1h", "next": "5m"}, {"head": "1h", "memo": "5m"}, {"head": "1h", "memory": "1h", "tail": "5m"}}[i]
		if !reflect.DeepEqual(marks, want) || bytes.Contains(body["system"], []byte("cache_control")) || !bytes.Contains(body["thinking"], []byte("drop_block")) {
			t.Fatal(string(raw))
		}
	}
}
func checkOpenAIBodies(t *testing.T, bodies [][]byte) {
	t.Helper()
	var key []byte
	for i, raw := range bodies {
		body := fields(t, raw)
		if i == 0 {
			key = body["prompt_cache_key"]
		}
		checkOpenAIMarkers(t, body, i, key)
	}
}

func checkOpenAIMarkers(t *testing.T, body map[string]json.RawMessage, i int, key []byte) {
	t.Helper()
	markers := 1
	if i == 3 {
		markers = 2
	}
	if !bytes.Equal(key, body["prompt_cache_key"]) || len(key) < 3 || string(body["prompt_cache_options"]) != `{"ttl":"12h"}` || bytes.Count(body["input"], []byte("prompt_cache_breakpoint")) != markers {
		t.Fatal(body)
	}
	var msgs []struct{ Content []map[string]any }
	if err := json.Unmarshal(body["input"], &msgs); err != nil {
		t.Fatal(err)
	}
	for j, msg := range msgs {
		_, marked := msg.Content[0]["prompt_cache_breakpoint"]
		if marked != (j == 0 || (i == 3 && j == 1)) {
			t.Fatal("wrong input boundary", i, j)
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
