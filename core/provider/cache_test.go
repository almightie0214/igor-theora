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
	put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"implementer":%s,"reviewer":%s}}`, list, list))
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
			var bodies [][]byte
			role := captureRole(t, name, "gpt-5.6", false, func(_ *http.Request, raw []byte) { bodies = append(bodies, raw) })
			req := codex.Request{RunID: "stable", Instructions: "contract", Items: []codex.Item{userItem("head")}, LongCache: []int{0},
				Tools: []codex.ToolSpec{{Name: "read", Description: "read files", Parameters: json.RawMessage(`{"type":"object"}`)}}}
			send := func() {
				t.Helper()
				res, err := role.Complete(t.Context(), req)
				if err != nil {
					t.Fatal(err)
				}
				checkWireUsage(t, res, name)
			}
			send()
			req.Items = append(req.Items, codex.Item{Kind: "message", Role: "assistant", Text: "old"}, userItem("next"))
			send()
			req.Items = append(req.Items, userItem("memo"))
			send()
			req.Items = []codex.Item{userItem("head"), userItem("memory"), userItem("tail")}
			req.LongCache = []int{0, 1}
			send()
			if name == "claude" {
				checkClaudeBodies(t, bodies)
			} else {
				checkOpenAIBodies(t, bodies)
			}
		})
	}
}

func checkClaudeBodies(t *testing.T, bodies [][]byte) {
	t.Helper()
	var previous []byte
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
		// Only the moving 5m marker and closing message/array delimiters can change.
		prefix := bytes.Replace(raw, []byte(`"cache_control":{"ttl":"5m","type":"ephemeral"},`), nil, 1)
		end := bytes.Index(prefix, []byte(`]}],"model":`))
		if end < 0 {
			t.Fatal("missing end of message contents")
		}
		if i == 1 || i == 2 {
			if !bytes.HasPrefix(prefix, previous) {
				t.Fatal("wire prefix changed", i)
			}
		}
		previous = prefix[:end]
	}
}
func checkOpenAIBodies(t *testing.T, bodies [][]byte) {
	t.Helper()
	var previous, key []byte
	for i, raw := range bodies {
		body := fields(t, raw)
		if i == 0 {
			key = body["prompt_cache_key"]
		}
		checkOpenAIMarkers(t, body, i, key)
		// Only the input array's closing delimiter and subsequent body fields move.
		end := bytes.Index(raw, []byte(`],"instructions":`))
		if end < 0 {
			t.Fatal("missing end of input")
		}
		if i == 1 || i == 2 {
			if !bytes.HasPrefix(raw, previous) {
				t.Fatal("wire prefix changed", i)
			}
		}
		previous = raw[:end]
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
