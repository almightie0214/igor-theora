package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func caseAccountProfileFailureKeepsFields(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "claude-auth.json")
	writeTestFile(t, path, `{"access_token":"a"}`)
	old := accountProfile{Email: "keep@example.invalid", Plan: "Pro"}
	got := askProfile(context.Background(), "claude", path, profileURLs{claude: "http://127.0.0.1:1/x"}, old)
	if got.Email != old.Email || got.Plan != old.Plan || got.Error == "" || got.At.IsZero() {
		t.Fatal(got)
	}
}

func caseAccountProfileRefresh(t *testing.T) {
	t.Parallel()
	dir, _, _, h := writeConsole(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer fake-access" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/claude" {
			if r.Header.Get("anthropic-beta") != "oauth-2025-04-20" || r.Header.Get("User-Agent") != "claude-cli/2.1.292 (external, cli)" {
				w.WriteHeader(400)
				return
			}
			w.Write([]byte(`{"account":{"email":"c@example.invalid"},"organization":{"organization_type":"claude_max","rate_limit_tier":"default_claude_max_5x","subscription_status":"active","subscription_created_at":"2026-01-31T07:23:12.6Z"}}`))
			return
		}
		w.Write([]byte(`{"email":"x@example.invalid","subscriptionTier":"GrokPro"}`))
	}))
	t.Cleanup(srv.Close)
	urls := profileURLs{claude: srv.URL + "/claude", xai: srv.URL + "/xai"}
	claudePath := consoleAccountFile(t, dir, "claude", "claude", "", "")
	xaiPath := consoleAccountFile(t, dir, "xai", "xai", "", "")

	earlier := time.Now().Add(-time.Minute)
	for _, path := range []string{claudePath, xaiPath} {
		if err := os.Chtimes(path, earlier, earlier); err != nil {
			t.Fatal(err)
		}
	}
	refreshProfiles(context.Background(), dir, urls)
	if calls.Load() != 2 {
		t.Fatal("calls", calls.Load())
	}
	refreshProfiles(context.Background(), dir, urls)
	if calls.Load() != 2 {
		t.Fatal("unchanged credentials asked again", calls.Load())
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(xaiPath, later, later); err != nil {
		t.Fatal(err)
	}
	refreshProfiles(context.Background(), dir, urls)
	if calls.Load() != 3 {
		t.Fatal("changed credential not asked again", calls.Load())
	}

	profiles := readProfiles(dir)
	failed := profiles["xai"]
	failed.Error, failed.At = "조회 실패", time.Now().Add(-2*profileMaxAge)
	profiles["xai"] = failed
	data, _ := json.Marshal(profiles)
	writeTestFile(t, profilesPath(dir), string(data))
	if err := os.Chtimes(xaiPath, failed.At.Add(-time.Minute), failed.At.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	refreshProfiles(context.Background(), dir, urls)
	if calls.Load() != 3 {
		t.Fatal("failed profile asked again without a credential change", calls.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := os.Chtimes(xaiPath, failed.At.Add(time.Minute), failed.At.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	refreshProfiles(ctx, dir, urls)
	if calls.Load() != 3 {
		t.Fatal("cancelled refresh still asked", calls.Load())
	}
	failed.Error = ""
	profiles["xai"] = failed
	data, _ = json.Marshal(profiles)
	writeTestFile(t, profilesPath(dir), string(data))
	rows := consoleRows(t, h, "/api/settings")
	want := map[string]consoleRow{
		"claude": {"name": "c@example.invalid", "plan": "Max 5x", "subscription_status": "active", "subscription_until": monthlyRenewal("2026-01-31T07:23:12.6Z", time.Now())},
		"xai":    {"name": "x@example.invalid", "plan": "GrokPro", "subscription_status": "", "subscription_until": ""},
	}
	for _, row := range rows {
		for k, v := range want[row["key"].(string)] {
			if row[k] != v {
				t.Fatalf("%s %s = %v want %v", row["key"], k, row[k], v)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".theora", "data", "account-profiles.json")); err != nil {
		t.Fatal(err)
	}
}
