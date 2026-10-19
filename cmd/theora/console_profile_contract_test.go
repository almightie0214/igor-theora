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

func profileSettingsReads(t *testing.T) {
	for _, route := range []string{"ui", "api"} {
		t.Run(route, func(t *testing.T) {
			dir, s, _, h := writeConsole(t)
			if route == "api" {
				h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					value, err, code := consoleCurrentAPI(r, s, dir)
					consoleJSON(w, value, err, code)
				})
			}
			profileSettingsWait(t, dir, h)
		})
	}
}

func profileSettingsWait(t *testing.T, dir string, h http.Handler) {
	started, release := make(chan struct{}, 1), make(chan struct{}, 1)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		started <- struct{}{}
		select {
		case <-release:
			w.Write([]byte(`{"email":"new@example.invalid","subscriptionTier":"GrokPro"}`))
		case <-r.Context().Done():
		}
	}))
	defer func() { close(release); srv.Close() }()
	before := accountProfileURLs
	accountProfileURLs = profileURLs{xai: srv.URL}
	defer func() { accountProfileURLs = before }()
	consoleAccountFile(t, dir, "xai", "xai", "", "")
	data, _ := json.Marshal(map[string]accountProfile{"xai": {Email: "saved@example.invalid", Plan: "Saved", At: time.Now().Add(-time.Hour)}})
	writeTestFile(t, profilesPath(dir), string(data))
	read := func(query string) <-chan *httptest.ResponseRecorder {
		done := make(chan *httptest.ResponseRecorder, 1)
		r := httptest.NewRequest("GET", "http://localhost:1234/api/settings"+query, nil).WithContext(contractContext(t))
		go func() {
			out := httptest.NewRecorder()
			h.ServeHTTP(out, r)
			done <- out
		}()
		return done
	}
	check := func(out *httptest.ResponseRecorder, email, plan string) {
		var value struct{ Accounts []consoleRow }
		if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &value) != nil {
			t.Fatal(out.Code, out.Body)
		}
		for _, row := range value.Accounts {
			if row["key"] == "xai" && row["name"] == email && row["plan"] == plan {
				return
			}
		}
		t.Fatal("profile missing", value.Accounts)
	}
	for _, query := range []string{"", "?profiles=0", "?profiles=true"} {
		done := read(query)
		select {
		case out := <-done:
			check(out, "saved@example.invalid", "Saved")
		case <-started:
			release <- struct{}{}
			<-done
			t.Fatal("plain settings waited for profile server", query)
		}
		if calls.Load() != 0 {
			t.Fatal("plain settings called profile server", calls.Load())
		}
	}
	done := read("?profiles=1")
	select {
	case <-started:
	case out := <-done:
		t.Fatal("explicit settings did not wait for profile server", out.Body)
	}
	release <- struct{}{}
	check(<-done, "new@example.invalid", "GrokPro")
	if calls.Load() != 1 {
		t.Fatal("explicit profile calls", calls.Load())
	}
}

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
	profileSettingsReads(t)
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
	before := accountProfileURLs
	accountProfileURLs = profileURLs{claude: srv.URL + "/claude", xai: srv.URL + "/xai"}
	defer func() { accountProfileURLs = before }()
	read := func() { consoleRows(t, h, "/api/settings?profiles=1") }
	claudePath := consoleAccountFile(t, dir, "claude", "claude", "", "")
	xaiPath := consoleAccountFile(t, dir, "xai", "xai", "", "")

	earlier := time.Now().Add(-time.Minute)
	for _, path := range []string{claudePath, xaiPath} {
		if err := os.Chtimes(path, earlier, earlier); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if calls.Load() != 2 {
		t.Fatal("calls", calls.Load())
	}
	read()
	if calls.Load() != 2 {
		t.Fatal("unchanged credentials asked again", calls.Load())
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(xaiPath, later, later); err != nil {
		t.Fatal(err)
	}
	read()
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
	read()
	if calls.Load() != 3 {
		t.Fatal("failed profile asked again without a credential change", calls.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := os.Chtimes(xaiPath, failed.At.Add(time.Minute), failed.At.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("GET", "http://localhost:1234/api/settings?profiles=1", nil).WithContext(ctx)
	h.ServeHTTP(httptest.NewRecorder(), request)
	if calls.Load() != 3 {
		t.Fatal("cancelled refresh still asked", calls.Load())
	}
	failed.Error = ""
	profiles["xai"] = failed
	data, _ = json.Marshal(profiles)
	writeTestFile(t, profilesPath(dir), string(data))
	read()
	if calls.Load() != 4 {
		t.Fatal("day-old successful profile not asked again", calls.Load())
	}
	profileSettingsFields(t, dir, h)
}

func profileSettingsFields(t *testing.T, dir string, h http.Handler) {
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
