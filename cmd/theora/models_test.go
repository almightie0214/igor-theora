package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	cli "github.com/almightie0214/igor-theora/cmd/theora"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

type localTransport struct{ local *url.URL }

func (tr localTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = tr.local.Scheme, tr.local.Host
	return http.DefaultTransport.RoundTrip(r)
}
func TestModelsCommand(t *testing.T) {
	t.Parallel()
	c := newTaskCLI(t)
	home := c.home
	profileHome := filepath.Join(c.profile, ".theora")
	writeFile(t, filepath.Join(home, "config/theora.json"), `{"roles":{
		"orchestrator":[{"provider":"codex","model":"planner","effort":"low","context_window":7000}],
		"implementer":[{"provider":"codex","model":"missing","effort":"low"},{"provider":"claude","model":"c","effort":"low"}],
		"reviewer":[{"provider":"codex","model":"g","effort":"high"},{"provider":"claude","model":"c","effort":"high"}]}}`)
	writeFile(t, filepath.Join(profileHome, "secrets/codex-auth.json"), `{"provider":"codex","api_key":"codex"}`)
	writeFile(t, filepath.Join(profileHome, "secrets/claude-auth.json"), `{"provider":"claude","api_key":"claude"}`)
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveModels(t.Context(), "claude", map[string]codex.Model{"c": {Window: 500, Efforts: []string{}}}); err != nil {
		t.Fatal(err)
	}
	var dropHigh atomic.Bool
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var body struct{ Model string }
			json.NewDecoder(r.Body).Decode(&body)
			asked = append(asked, r.Host+" "+body.Model)
			http.Error(w, "denied", http.StatusUnauthorized)
			return
		}
		if r.Method != "GET" || r.URL.Path != "/v1/models" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		fmt.Fprintf(w, `{"data":[{"id":"planner","context_length":4000,"supported_reasoning_levels":null},
			{"id":"g-version","aliases":["g"],"context_length":3000,"supported_reasoning_levels":[{"effort":"high"},{"effort":"low"}],"service_tiers":[{"id":"priority"},{"id":"ultrafast"}]},
			{"id":"c","context_length":2000,"capabilities":{"effort":{"max":{"supported":true},"high":{"supported":%t},"xhigh":{"supported":false},"low":{"supported":true},"supported":true}},"service_tiers":[]}]}`, !dropHigh.Load())
	}))
	defer server.Close()
	addr, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: localTransport{addr}}
	var out bytes.Buffer
	if err := cli.Command(t.Context(), []string{"models", "claude"}, home, c.profile, client, &out); err != nil || strings.TrimSpace(out.String()) != "claude/c 500 → 2000 · effort max, high, low · tier 없음" {
		t.Fatal(out.String(), err)
	}
	out.Reset()
	dropHigh.Store(true)
	const unsupported = `roles.reviewer: claude/c는 effort "high"를 지원하지 않습니다(지원: max, low)`
	if err := cli.Command(t.Context(), []string{"models"}, home, c.profile, client, &out); err == nil || !strings.Contains(err.Error(), unsupported) {
		t.Fatal(out.String(), err)
	}
	for _, want := range []string{"codex/missing 0 → 실패", "codex/g 0 → 3000 · effort high, low · tier priority, ultrafast", "codex/planner 0 → 7000 · effort 모름 · tier 모름", "claude/c 2000 → 실패: " + unsupported} {
		if strings.Count(out.String(), want) != 1 {
			t.Fatal(out.String())
		}
	}
	for p, want := range map[string]map[string]codex.Model{
		"codex":  {"g": {Window: 3000, Efforts: []string{"high", "low"}, ServiceTiers: []string{"priority", "ultrafast"}}, "planner": {Window: 7000, Configured: true}},
		"claude": {"c": {Window: 2000, Efforts: []string{"max", "low"}, ServiceTiers: []string{}}},
	} {
		values, err := db.LoadModels(t.Context(), p)
		if err != nil || !reflect.DeepEqual(values, want) {
			t.Fatal(p, values, err)
		}
	}
	c.checkConsoleModelList()
	c.checkRunSkipsUnfitTargets(client, &asked)
}

// checkConsoleModelList: the console lists the models the command saved and offers those it can use.
func (c *taskCLI) checkConsoleModelList() {
	t := c.t
	t.Helper()
	// The console's model list shows what the command saved.
	var got []map[string]any
	console := startHomeConsole(t, c.home, c.profile)
	console.getJSON("/api/models", &got)
	listed := []map[string]any{
		{"provider": "claude", "model": "c", "context_window": 2000.0, "configured": false, "efforts": []any{"max", "low"}, "service_tiers": []any{}},
		{"provider": "codex", "model": "g", "context_window": 3000.0, "configured": false, "efforts": []any{"high", "low"}, "service_tiers": []any{"priority", "ultrafast"}},
		{"provider": "codex", "model": "planner", "context_window": 7000.0, "configured": true, "efforts": nil, "service_tiers": nil},
	}
	if !reflect.DeepEqual(got, listed) {
		t.Fatalf("models: %#v", got)
	}
	// A new conversation offers the models of logged-in providers whose efforts are known.
	var offered struct {
		Models []struct{ Provider, Model string }
	}
	console.getJSON("/api/conversations/models", &offered)
	if want := []struct{ Provider, Model string }{{"claude", "c"}, {"codex", "g"}}; !reflect.DeepEqual(offered.Models, want) {
		t.Fatalf("conversation models: %+v", offered.Models)
	}
}

// checkRunSkipsUnfitTargets: a run passes over targets its models cannot serve.
func (c *taskCLI) checkRunSkipsUnfitTargets(client *http.Client, asked *[]string) {
	t := c.t
	t.Helper()
	home := c.home
	// A target whose model lacks the configured tier or effort is passed over: the run asks the next target.
	id := c.add()
	writeFile(t, filepath.Join(home, "config/theora.json"), `{"roles":{
		"orchestrator":[{"provider":"codex","model":"g","effort":"high","service_tier":"flex"},{"provider":"claude","model":"c","effort":"high"},{"provider":"codex","model":"planner","effort":"low"}],
		"implementer":[{"provider":"claude","model":"c","effort":"low"}],
		"reviewer":[{"provider":"claude","model":"c","effort":"low"}]}}`)
	if err := cli.Command(t.Context(), []string{"run", id}, home, c.profile, client, io.Discard); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*asked, []string{"api.openai.com planner"}) {
		t.Fatalf("model requests %v", *asked)
	}
}
