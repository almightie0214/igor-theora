package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func caseAccountProfileFailureKeepsFields(t *testing.T) {
	testHome(t)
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
	t.Run("Codex", caseCodexProfileRefresh)
	testHome(t)
	dir, s, _, h := writeConsole(t)
	var calls atomic.Int32
	started, held := make(chan struct{}, 1), make(chan struct{})
	release := sync.OnceFunc(func() { close(held) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-held:
		case <-r.Context().Done():
			return
		}
		if r.Header.Get("Authorization") != "Bearer fake-access" {
			t.Error("profile authorization", r.Header)
		}
		if r.URL.Path == "/claude" {
			if r.Header.Get("anthropic-beta") != "oauth-2025-04-20" || r.Header.Get("User-Agent") != "claude-cli/2.1.292 (external, cli)" {
				t.Error("Claude profile headers", r.Header)
			}
			w.Write([]byte(`{"account":{"email":"c@example.invalid"},"organization":{"organization_type":"claude_max","rate_limit_tier":"default_claude_max_5x","subscription_status":"active","subscription_created_at":"2026-01-31T07:23:12.6Z"}}`))
			return
		}
		w.Write([]byte(`{"email":"x@example.invalid","subscriptionTier":"GrokPro"}`))
	}))
	defer srv.Close()
	defer release()
	before := accountProfileURLs
	accountProfileURLs = profileURLs{claude: srv.URL + "/claude", xai: srv.URL + "/xai"}
	defer func() { accountProfileURLs = before }()
	read := func(query string, want int32) []consoleRow {
		rows := consoleRows(t, h, "/api/settings"+query)
		if calls.Load() != want {
			t.Fatalf("%s: profile calls %d want %d", query, calls.Load(), want)
		}
		return rows
	}
	stamp := func(path string, at time.Time) {
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	claudePath := consoleAccountFile(t, dir, "claude", "claude", "", "")
	xaiPath := consoleAccountFile(t, dir, "xai", "xai", "", "")
	stamp(claudePath, time.Now().Add(-time.Minute))
	stamp(xaiPath, time.Now().Add(-time.Minute))
	writeTestFile(t, profilesPath(dir), `{"xai":{"email":"saved@example.invalid","plan":"Saved","at":"2020-01-01T00:00:00Z"}}`)
	for _, query := range []string{"", "?profiles=0", "?profiles=true"} {
		profileSettingsFields(t, dir, read(query, 0), map[string]consoleRow{"xai": {"name": "saved@example.invalid", "plan": "Saved"}})
	}
	ctx := contractContext(t)
	out, done := httptest.NewRecorder(), make(chan struct{})
	go func() {
		h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/settings?profiles=1", nil).WithContext(ctx))
		close(done)
	}()
	select {
	case <-started:
	case <-done:
		t.Fatal("explicit settings did not wait for profile server")
	case <-ctx.Done():
		t.Fatal("profile server never started")
	}
	release()
	awaitSignal(t, done)
	want := map[string]consoleRow{
		"claude": {"name": "c@example.invalid", "plan": "Max 5x", "subscription_status": "active", "subscription_until": ""},
		"xai":    {"name": "x@example.invalid", "plan": "GrokPro", "subscription_status": "", "subscription_until": ""},
	}
	profileSettingsFields(t, dir, read("", 2), want)
	read("?profiles=1", 2)
	h = uiHandler(s, dir, "127.0.0.1:1234", "")
	stamp(xaiPath, time.Now().Add(time.Minute))
	for _, query := range []string{"", "?profiles=0", "?profiles=true"} {
		read(query, 2)
	}
	profileSettingsFields(t, dir, read("?profiles=1", 3), want)
	profiles := readProfiles(dir)
	failed := profiles["xai"]
	failed.Error, failed.At = "조회 실패", time.Now().Add(-2*profileMaxAge)
	profiles["xai"] = failed
	data, _ := json.Marshal(profiles)
	writeTestFile(t, profilesPath(dir), string(data))
	stamp(xaiPath, failed.At.Add(-time.Minute))
	read("?profiles=1", 3)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stamp(xaiPath, failed.At.Add(time.Minute))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "http://localhost:1234/api/settings?profiles=1", nil).WithContext(ctx))
	read("", 3)
	failed.Error = ""
	profiles["xai"] = failed
	data, _ = json.Marshal(profiles)
	writeTestFile(t, profilesPath(dir), string(data))
	profileSettingsFields(t, dir, read("?profiles=1", 4), want)
}

func caseCodexProfileRefresh(t *testing.T) {
	testHome(t)
	project, _, _, h := writeConsole(t)
	now := time.Now().UTC().Truncate(time.Second)
	var calls, status atomic.Int32
	status.Store(http.StatusOK)
	until := now.Add(time.Hour)
	var subscriptionUntil atomic.Int64
	subscriptionUntil.Store(until.Unix())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/backend-api/subscriptions" || r.URL.Query().Get("account_id") != "account & one" {
			t.Error("subscription request", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer fake-access" || r.Header.Get("ChatGPT-Account-Id") != "account & one" || r.Header.Get("User-Agent") != "claude-cli/2.1.292 (external, cli)" {
			t.Error("subscription headers", r.Header)
		}
		w.WriteHeader(int(status.Load()))
		_ = json.NewEncoder(w).Encode(consoleRow{"plan_type": "pro", "active_until": time.Unix(subscriptionUntil.Load(), 0).UTC().Format(time.RFC3339)})
	}))
	defer srv.Close()
	before := accountProfileURLs
	accountProfileURLs = profileURLs{codex: srv.URL + "/backend-api/subscriptions"}
	defer func() { accountProfileURLs = before }()
	path := consoleAccountFile(t, project, "codex", "codex", "", "account & one")
	modified := now.Add(-72 * time.Hour)
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(settingsDir(), "codex-auth-2.json"), `{"provider":"codex","api_key":"test-api-key"}`)
	read := func(want int32, plan, expiry string) {
		t.Helper()
		rows := consoleRows(t, h, "/api/settings?profiles=1")
		if calls.Load() != want {
			t.Fatalf("profile calls %d want %d", calls.Load(), want)
		}
		profileSettingsFields(t, project, rows, map[string]consoleRow{
			"codex":   {"plan": plan, "subscription_until": expiry},
			"codex-2": {"plan": "", "subscription_until": ""},
		})
	}
	save := func(at, expiry time.Time) {
		t.Helper()
		profiles := readProfiles(project)
		profile := profiles["codex"]
		profile.At, profile.Until = at, expiry
		profiles["codex"] = profile
		if err := writeConfigJSON(filepath.Dir(profilesPath(project)), filepath.Base(profilesPath(project)), profiles); err != nil {
			t.Fatal(err)
		}
	}
	read(1, "Pro", until.Format(time.RFC3339))
	read(1, "Pro", until.Format(time.RFC3339))
	// The cached expiry passed after the last query. Recheck once even under 24h.
	until = now.Add(-time.Hour)
	subscriptionUntil.Store(until.Unix())
	save(now.Add(-2*time.Hour), until)
	read(2, "Pro", until.Format(time.RFC3339))
	read(2, "Pro", until.Format(time.RFC3339))
	// The daily age independently expires a still-future subscription cache.
	until = now.Add(time.Hour)
	subscriptionUntil.Store(until.Unix())
	save(now.Add(-25*time.Hour), until)
	read(3, "Pro", until.Format(time.RFC3339))
	read(3, "Pro", until.Format(time.RFC3339))
	// A newer credential file invalidates the cache even within 24 hours.
	profile := readProfiles(project)["codex"]
	if err := os.Chtimes(path, profile.At.Add(time.Minute), profile.At.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	read(4, "Pro", until.Format(time.RFC3339))
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
	status.Store(http.StatusServiceUnavailable)
	save(now.Add(-25*time.Hour), until)
	read(5, "", "")
	if profile := readProfiles(project)["codex"]; profile.Error == "" || !profile.Until.IsZero() {
		t.Fatal("failed lookup retained expiry", profile)
	}
	read(5, "", "")
	save(now.Add(-25*time.Hour), time.Time{})
	read(6, "", "")
}

func profileSettingsFields(t *testing.T, dir string, rows []consoleRow, want map[string]consoleRow) {
	t.Helper()
	seen := map[string]bool{}
	for _, row := range rows {
		seen[row["key"].(string)] = true
		for k, v := range want[row["key"].(string)] {
			if row[k] != v {
				t.Fatalf("%s %s = %v want %v", row["key"], k, row[k], v)
			}
		}
	}
	for key := range want {
		if !seen[key] {
			t.Fatal("missing profile row", key)
		}
	}
	if _, err := os.Stat(profilesPath(dir)); err != nil {
		t.Fatal(err)
	}
}
