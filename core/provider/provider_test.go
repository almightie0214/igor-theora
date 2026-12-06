package provider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type transport func(*http.Request) *http.Response

func (send transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodGet && r.URL.Path == "/v1/language-models" {
		return reply(200, `{"models":[{"id":"version","max_prompt_length":1000,"aliases":["test-model"]}]}`), nil
	}
	if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/models") {
		return reply(200, `{"data":[{"id":"first","context_length":1000},{"id":"next","context_length":1000},{"id":"review","context_length":1000},{"id":"m","context_length":1000},{"id":"model","context_length":1000},{"id":"test-model","context_length":1000}]}`), nil
	}
	return send(r), nil
}
func reply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

const completed = "data: {\"type\":\"response.completed\"}\n\n"
const claudeCompleted = "event: message_delta\ndata: {\"delta\":{\"stop_reason\":\"end_turn\"}}\n\nevent: message_stop\ndata: {}\n\n"

func profileHome() string { return filepath.Join(os.Getenv("USERPROFILE"), ".theora") }

func put(t *testing.T, home, path, body string) {
	t.Helper()
	path = filepath.Join(home, path)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRoleOrder(t *testing.T) {
	const config = `{"other":false,"roles":{"orchestrator":[{"provider":"codex","model":"m","effort":"low"}],"implementer":[{"provider":"agy"},{"provider":"codex","model":"first","effort":"high","service_tier":"priority"},{"provider":"claude","model":"next","effort":"low"}],"reviewer":[{"provider":"claudecode"},{"provider":"claude","model":"review","effort":"high"}]}}`
	for _, tc := range []struct {
		name  string
		stops []string
		want  []string
	}{
		{"first", nil, []string{"B/first"}},
		{"quota to next account", []string{"usage_limit_reached"}, []string{"B/first", "A/first"}},
		{"persistent rate limit", slices.Repeat([]string{"rate_limit_exceeded"}, 6), append(slices.Repeat([]string{"B/first"}, 6), "A/first")},
		{"all accounts blocked", []string{"usage_limit_reached", "unauthorized", "insufficient_quota"}, []string{"B/first", "A/first", "C/first", "D/next"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := testdir.Home(t)
			put(t, home, "config/theora.json", config)
			for file, key := range map[string]string{"codex-auth": "A", "codex-auth-10": "C", "codex-auth-2": "B"} {
				put(t, profileHome(), "secrets/"+file+".json", fmt.Sprintf(`{"provider":"codex","api_key":%q}`, key))
			}
			put(t, profileHome(), "secrets/claude-auth.json", `{"provider":"claude","api_key":"D"}`)
			put(t, profileHome(), "secrets/accounts.json", `{"codex":["codex-2"]}`)
			var calls []string
			send := roleTransport(t, tc.stops, &calls)
			roles, err := provider.Load(home, io.Discard, &http.Client{Transport: send}, openStore(t, home))
			if err != nil {
				t.Fatal(err)
			}
			res, err := roles.Implementer.Complete(t.Context(), codex.Request{})
			if err != nil || res.Status != "completed" || !slices.Equal(calls, tc.want) {
				t.Fatalf("%v %v calls %v", res, err, calls)
			}
			if tc.name == "first" {
				checkRetryTargets(t, roles.Implementer)
			}
			calls = nil
			res, err = roles.Reviewer.Complete(t.Context(), codex.Request{})
			if err != nil || res.Model != "review" || !slices.Equal(calls, []string{"D/review"}) {
				t.Fatalf("%v %v calls %v", res, err, calls)
			}
		})
	}
}

func TestNoRoleTargets(t *testing.T) {
	const valid = `[{"provider":"codex","model":"m","effort":"high"}]`
	home := testdir.Home(t)
	put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"implementer":%[1]s,"reviewer":%[1]s}}`, valid))
	if _, err := provider.Load(home, nil, nil, openStore(t, home)); err == nil || !strings.Contains(err.Error(), "roles.orchestrator") {
		t.Fatalf("missing orchestrator: %v", err)
	}
	for _, tc := range []struct{ impl, review, missing string }{
		{"[]", valid, "implementer"}, {valid, "[]", "reviewer"}, {valid, `[{"provider":"agy"}]`, "reviewer"},
	} {
		home := testdir.Home(t)
		put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"orchestrator":%s,"implementer":%s,"reviewer":%s}}`, valid, tc.impl, tc.review))
		_, err := provider.Load(home, io.Discard, nil, openStore(t, home))
		if err == nil || !strings.Contains(err.Error(), "roles."+tc.missing) {
			t.Fatalf("expected %s error, got %v", tc.missing, err)
		}
	}
}

func TestConversationRoles(t *testing.T) {
	const targets = `[{"provider":"codex","model":"m","effort":"high"}]`
	home := testdir.Home(t)
	states := openStore(t, home)
	for _, extra := range []string{"", `,"assistant":` + targets + `,"reader":` + targets} {
		put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s%[2]s}}`, targets, extra))
		roles, err := provider.Load(home, nil, nil, states)
		if err != nil || (roles.Assistant != nil) != (extra != "") || (roles.Reader != nil) != (extra != "") {
			t.Fatalf("roles %+v, %v", roles, err)
		}
	}
}

func TestAllBlocked(t *testing.T) {
	home := accountHome(t, true)
	db := openStore(t, home)
	quota := codex.Quota{Windows: []codex.QuotaWindow{{UsedPercent: 100, ResetsAt: time.Now().Add(time.Hour)}}}
	for _, key := range []string{"codex", "codex-2"} {
		if err := db.Save("codex", key, quota, provider.State{}); err != nil {
			t.Fatal(err)
		}
	}
	roles, err := provider.Load(home, nil, &http.Client{Transport: transport(func(*http.Request) *http.Response {
		t.Fatal("blocked account made a request")
		return nil
	})}, db)
	if err != nil {
		t.Fatal(err)
	}
	_, err = roles.Orchestrator.Complete(t.Context(), codex.Request{})
	if last, ok := errors.AsType[*codex.ErrQuotaReached](err); !errors.Is(err, provider.ErrAllBlocked) || !ok || last.Body != "codex-2" {
		t.Fatalf("blocked accounts: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := roles.Orchestrator.Complete(ctx, codex.Request{}); !errors.Is(err, context.Canceled) || errors.Is(err, provider.ErrAllBlocked) {
		t.Fatalf("canceled: %v", err)
	}
	t.Setenv("USERPROFILE", testdir.New(t))
	t.Setenv("HOME", os.Getenv("USERPROFILE"))
	roles, err = provider.Load(home, nil, nil, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := roles.Orchestrator.Complete(t.Context(), codex.Request{}); !errors.Is(err, codex.ErrNotLoggedIn) || errors.Is(err, provider.ErrAllBlocked) {
		t.Fatalf("no accounts: %v", err)
	}
}

func TestReasoningStaysWithIssuingAccount(t *testing.T) {
	home := testdir.Home(t)
	list := `[{"provider":"codex","model":"m","effort":"high"}]`
	put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s}}`, list))
	put(t, profileHome(), "secrets/codex-auth.json", `{"provider":"codex","api_key":"first"}`)
	put(t, profileHome(), "secrets/codex-auth-2.json", `{"provider":"codex","api_key":"second"}`)
	attempts := 0
	send := transport(func(req *http.Request) *http.Response {
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatal(err)
		}
		attempts++
		switch attempts {
		case 1:
			return reply(200, "data: "+`{"type":"response.output_item.done","item":{"type":"reasoning","encrypted_content":"private-reasoning"}}`+"\n\n"+completed)
		case 2:
			if !bytes.Contains(raw, []byte("private-reasoning")) {
				t.Fatal("lost same-account reasoning")
			}
			return reply(401, "denied")
		default:
			if req.Header.Get("Authorization") != "Bearer second" || bytes.Contains(raw, []byte("private-reasoning")) || !bytes.Contains(raw, []byte("follow-up")) {
				t.Fatal("wrong fallback transcript or account")
			}
			return reply(200, completed)
		}
	})
	roles, err := provider.Load(home, io.Discard, &http.Client{Transport: send}, openStore(t, home))
	if err != nil {
		t.Fatal(err)
	}
	first, err := roles.Implementer.Complete(t.Context(), codex.Request{})
	if err != nil {
		t.Fatal(err)
	}
	items := append(first.Items, codex.Item{Kind: "message", Role: "user", Text: "follow-up"})
	for range 2 {
		res, err := roles.Implementer.Complete(t.Context(), codex.Request{Items: items})
		if err != nil || res.Account != "codex-2" {
			t.Fatalf("fallback: %v %v", res.Account, err)
		}
	}
	if attempts != 4 {
		t.Fatalf("expected rejected account to stay blocked, got %d requests", attempts)
	}
}

func TestQuotaWindowSharedAcrossRoles(t *testing.T) {
	home := testdir.Home(t)
	list := `[{"provider":"codex","model":"model","effort":"high"}]`
	put(t, home, "config/theora.json", fmt.Sprintf(`{"roles":{"orchestrator":%[1]s,"implementer":%[1]s,"reviewer":%[1]s}}`, list))
	for i, key := range []string{"primary", "other"} {
		name := []string{"codex-auth", "codex-auth-2"}[i]
		put(t, profileHome(), "secrets/"+name+".json", fmt.Sprintf(`{"provider":"codex","access_token":%q,"refresh_token":"fake","expires_at":%q,"account_id":"fake"}`, key, time.Now().Add(time.Hour).Format(time.RFC3339)))
	}
	var calls []string
	send := transport(func(req *http.Request) *http.Response {
		key := req.Header.Get("Authorization")
		calls = append(calls, key)
		r := reply(200, completed)
		if key == "Bearer primary" {
			return fullWindow(r)
		}
		return r
	})
	roles, err := provider.Load(home, io.Discard, &http.Client{Transport: send}, openStore(t, home))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*provider.Role{roles.Implementer, roles.Orchestrator, roles.Reviewer} {
		if _, err := r.Complete(t.Context(), codex.Request{}); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(calls, []string{"Bearer primary", "Bearer other", "Bearer other"}) {
		t.Fatal(calls)
	}
}

func roleTransport(t *testing.T, stops []string, calls *[]string) transport {
	return func(req *http.Request) *http.Response {
		var body struct {
			Model        string
			ServiceTier  string `json:"service_tier"`
			Reasoning    struct{ Effort string }
			OutputConfig struct{ Effort string } `json:"output_config"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		key := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
		if key == "" {
			key = req.Header.Get("x-api-key")
		}
		*calls = append(*calls, key+"/"+body.Model)
		switch req.URL.Host {
		case "api.openai.com":
			if body.ServiceTier != "priority" || body.Reasoning.Effort != "high" {
				t.Fatal(body)
			}
		case "api.anthropic.com":
			if body.Model == "next" && body.OutputConfig.Effort != "low" || body.Model == "review" && body.OutputConfig.Effort != "high" {
				t.Fatal(body)
			}
			return reply(200, claudeCompleted)
		default:
			t.Fatalf("unexpected host %s", req.URL.Host)
		}
		if len(*calls) <= len(stops) {
			code := stops[len(*calls)-1]
			if code == "unauthorized" {
				return reply(401, "denied")
			}
			r := reply(429, fmt.Sprintf(`{"error":{"code":%q}}`, code))
			r.Header.Set("Retry-After", "0")
			return r
		}
		return reply(200, completed)
	}
}

func checkRetryTargets(t *testing.T, role *provider.Role) {
	t.Helper()
	first := codex.Destination{Provider: "codex", Model: "first"}
	for _, tc := range []struct {
		next  bool
		model string
	}{{false, "first"}, {true, "next"}} {
		retry := role.RetryTarget(first, tc.next)
		if retry == nil {
			t.Fatalf("missing retry target %s", tc.model)
		}
		result, err := retry.Complete(t.Context(), codex.Request{})
		if err != nil || result.Model != tc.model {
			t.Fatalf("retry target %s: %s, %v", tc.model, result.Model, err)
		}
	}
	if role.RetryTarget(codex.Destination{Provider: "claude", Model: "next"}, true) != nil {
		t.Fatal("unexpected third target")
	}
}
