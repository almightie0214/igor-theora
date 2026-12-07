package main_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	cli "github.com/almightie0214/igor-theora/cmd/theora"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type localTransport struct{ local *url.URL }

func TestConsoleModels(t *testing.T) {
	c := startConsole(t)
	stamp := time.Date(2026, 12, 7, 1, 2, 3, 0, time.UTC)
	for p, models := range map[string]map[string]codex.Model{
		"codex":  {"b": {Window: 300, Configured: true}, "a": {Window: 200, Efforts: []string{"low"}, ServiceTiers: []string{"priority"}}},
		"claude": {"c": {Window: 100, Efforts: []string{}}},
	} {
		if err := c.db.SaveModels(t.Context(), p, models, stamp); err != nil {
			t.Fatal(err)
		}
	}
	var got []map[string]any
	c.getJSON("/api/models", &got)
	want := []map[string]any{
		{"provider": "claude", "model": "c", "context_window": 100.0, "configured": false, "efforts": []any{}, "service_tiers": nil, "queried_at": "2026-12-07T01:02:03Z"},
		{"provider": "codex", "model": "a", "context_window": 200.0, "configured": false, "efforts": []any{"low"}, "service_tiers": []any{"priority"}, "queried_at": "2026-12-07T01:02:03Z"},
		{"provider": "codex", "model": "b", "context_window": 300.0, "configured": true, "efforts": nil, "service_tiers": nil, "queried_at": "2026-12-07T01:02:03Z"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("models: %#v", got)
	}
}

func (tr localTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = tr.local.Scheme, tr.local.Host
	return http.DefaultTransport.RoundTrip(r)
}
func TestModelsCommand(t *testing.T) {
	home := testdir.Home(t)
	profileHome := filepath.Join(os.Getenv("USERPROFILE"), ".theora")
	writeFile(t, filepath.Join(home, "config/theora.json"), `{"roles":{
		"orchestrator":[{"provider":"codex","model":"planner","effort":"low"}],
		"implementer":[{"provider":"codex","model":"missing","effort":"low"},{"provider":"claude","model":"c","effort":"low"}],
		"reviewer":[{"provider":"codex","model":"g","effort":"high"},{"provider":"claude","model":"c","effort":"high"}]}}`)
	writeFile(t, filepath.Join(profileHome, "secrets/codex-auth.json"), `{"provider":"codex","api_key":"codex"}`)
	writeFile(t, filepath.Join(profileHome, "secrets/claude-auth.json"), `{"provider":"claude","api_key":"claude"}`)
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveModels(t.Context(), "claude", map[string]codex.Model{"c": {Window: 500, Efforts: []string{}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	var dropHigh atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	if err := cli.Command(t.Context(), []string{"models", "claude"}, client, &out); err != nil || strings.TrimSpace(out.String()) != "claude/c 500 → 2000 · effort max, high, low · tier 없음" {
		t.Fatal(out.String(), err)
	}
	out.Reset()
	dropHigh.Store(true)
	const unsupported = `roles.reviewer: claude/c는 effort "high"를 지원하지 않습니다(지원: max, low)`
	if err := cli.Command(t.Context(), []string{"models"}, client, &out); err == nil || !strings.Contains(err.Error(), unsupported) {
		t.Fatal(out.String(), err)
	}
	for _, want := range []string{"codex/missing 0 → 실패", "codex/g 0 → 3000 · effort high, low · tier priority, ultrafast", "codex/planner 0 → 4000 · effort 모름 · tier 모름", "claude/c 2000 → 실패: " + unsupported} {
		if strings.Count(out.String(), want) != 1 {
			t.Fatal(out.String())
		}
	}
	for p, want := range map[string]map[string]codex.Model{
		"codex":  {"g": {Window: 3000, Efforts: []string{"high", "low"}, ServiceTiers: []string{"priority", "ultrafast"}}, "planner": {Window: 4000}},
		"claude": {"c": {Window: 2000, Efforts: []string{"max", "low"}, ServiceTiers: []string{}}},
	} {
		values, err := db.LoadModels(t.Context(), p)
		if err != nil || !reflect.DeepEqual(values, want) {
			t.Fatal(p, values, err)
		}
	}
}
