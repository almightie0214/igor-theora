package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

const testClaudeKey = "sk-ant-test-account-0123456789abcd"

func writeClaudeKey(t *testing.T, project string, n int) string {
	dir := filepath.Join(project, ".theora", "config")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, accountFileName("claude", n, ".json"))
	if err := writeConfigJSON(dir, filepath.Base(path), map[string]string{"provider": "claude", "api_key": testClaudeKey}); err != nil {
		t.Fatal(err)
	}
	return path
}

func keyProvider(t *testing.T, project, endpoint string, now func() time.Time) *fileProvider {
	p := newFileProviderAt(project, nil, now)
	p.wake = "invalid-test-address"
	p.latest = func(context.Context, string) (string, error) {
		t.Error("key asked for CLI version")
		return "", errors.New("offline")
	}
	for _, key := range readAccountOrder(p.dir, "claude", nil) {
		_, n, _ := accountNumberFromKey("claude", key)
		file := &providerFile{path: filepath.Join(p.dir, accountFileName("claude", n, ".json"))}
		p.files[key] = file
		if _, err := p.loadClient("claude", file); err != nil {
			t.Fatal(err)
		}
		// OAuth's version lookup is unrelated to credit switching.
		if !file.auth.IsAPIKey() {
			file.checked = now()
		}
		switchClient(p, key, endpoint, func(r io.Reader) (codex.Response, error) {
			_, err := io.Copy(io.Discard, r)
			return codex.Response{Status: "completed"}, err
		})
	}
	return p
}

func TestCreditExhaustedSkipsAccount(t *testing.T) {
	t.Parallel()
	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start
	var keys, tokens atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "" {
			keys.Add(1)
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"credit balance is too low"}}`)
			return
		}
		tokens.Add(1)
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()
	project := t.TempDir()
	writeClaudeKey(t, project, 1)
	writeProviderLogin(t, filepath.Join(project, ".theora", "config", "claude-auth-2.json"), "claude", "second", start.Add(24*time.Hour), start)
	p := keyProvider(t, project, srv.URL, func() time.Time { return now })
	req := switchRequest()
	req.Provider = "claude"
	for _, elapsed := range []time.Duration{0, time.Second, time.Hour - time.Second} {
		now = start.Add(elapsed)
		result, err := p.Complete(context.Background(), req)
		if err != nil || result.Account != "claude-2" {
			t.Fatal(result, err)
		}
	}
	if keys.Load() != 1 || tokens.Load() != 3 {
		t.Fatal(keys.Load(), tokens.Load())
	}
	state := readStateFile(t, p.statePath).Accounts["claude"]
	if state.State != "exhausted" || state.Until != start.Add(time.Hour).Format(time.RFC3339) || !strings.HasPrefix(state.Reason, "credit: ") {
		t.Fatal(state)
	}
	now = start.Add(time.Hour)
	if _, err := p.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if keys.Load() != 2 {
		t.Fatal("did not retry at one hour", keys.Load())
	}
	// A new child discards credit cooldowns, including one just recorded.
	p = keyProvider(t, project, srv.URL, func() time.Time { return now })
	if _, err := p.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if keys.Load() != 3 {
		t.Fatal("restart kept credit cooldown", keys.Load())
	}
	checkOnlyCreditAccount(t, project, srv.URL, now, req)
}

func checkOnlyCreditAccount(t *testing.T, project, endpoint string, now time.Time, req codex.Request) {
	if err := logoutAccount(project, "claude", "claude-2"); err != nil {
		t.Fatal(err)
	}
	p := keyProvider(t, project, endpoint, func() time.Time { return now })
	_, err := p.Complete(context.Background(), req)
	var exhausted *codex.ErrAccountExhausted
	var rejected *codex.ErrProviderRejected
	if !errors.As(err, &exhausted) || errors.As(err, &rejected) || !errors.Is(err, codex.ErrProviderUnavailable) {
		t.Fatal("credit stop became auth wait", err)
	}
	if !exhausted.Until.Equal(now.Add(time.Hour)) {
		t.Fatal(exhausted)
	}
}

func TestClaudeKeyAccountSkipsSubscriptionCalls(t *testing.T) {
	t.Parallel()
	project, store, _, _ := writeConsole(t)
	writeClaudeKey(t, project, 2)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.WriteHeader(500) }))
	defer srv.Close()
	ctx := context.Background()
	p := keyProvider(t, project, srv.URL, func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) })
	if _, _, err := p.selectedClient(ctx, "claude"); err != nil {
		t.Fatal(err)
	}
	s := &childSignals{project: project, wake: "invalid-test-address", ctx: ctx, store: store, now: p.now, query: func(context.Context, string) (codex.Quota, error) {
		resp, err := http.Get(srv.URL)
		if err == nil {
			resp.Body.Close()
		}
		return codex.Quota{}, err
	}, due: func() []string { return []string{"claude-2"} }}
	s.refresh()
	s.poll()
	if s.done != nil {
		<-s.done
	}
	refreshProfiles(ctx, project, profileURLs{claude: srv.URL, xai: srv.URL})
	if hits.Load() != 0 {
		t.Fatal("subscription endpoint called", hits.Load())
	}
	rows, err := store.Quotas(ctx)
	if err != nil || len(rows) != 0 {
		t.Fatal("key created quota errors", rows, err)
	}
	if profiles := readProfiles(project); len(profiles) != 0 {
		t.Fatal("key created profile errors", profiles)
	}
}

func TestCreditExhaustedLateSuccess(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return
			}
		case 2:
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"credit balance is too low"}}`)
			return
		}
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()
	defer cancel()
	project := t.TempDir()
	writeClaudeKey(t, project, 1)
	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	now := start
	p := keyProvider(t, project, srv.URL, func() time.Time { return now })
	req := switchRequest()
	req.Provider = "claude"
	done := make(chan error, 1)
	go func() {
		result, err := p.Complete(ctx, req)
		if err == nil && (result.Status != "completed" || result.Account != "claude") {
			err = fmt.Errorf("late request result: %+v", result)
		}
		done <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	_, err := p.Complete(ctx, req)
	var exhausted *codex.ErrAccountExhausted
	if !errors.As(err, &exhausted) || !exhausted.Until.Equal(start.Add(time.Hour)) {
		t.Fatal("concurrent request did not record credit exhaustion", err)
	}
	before := readStateFile(t, p.statePath).Accounts["claude"]
	close(release)
	if err := <-done; err != nil {
		t.Fatal("delayed successful request", err)
	}
	if after := readStateFile(t, p.statePath).Accounts["claude"]; after != before {
		t.Fatal("late success cleared credit cooldown", before, after)
	}
	now = start.Add(time.Hour - time.Second)
	_, err = p.Complete(ctx, req)
	if !errors.As(err, &exhausted) || !exhausted.Until.Equal(start.Add(time.Hour)) || calls.Load() != 2 {
		t.Fatal("key used during credit cooldown", calls.Load(), err)
	}
	now = start.Add(time.Hour)
	result, err := p.Complete(ctx, req)
	if err != nil || result.Account != "claude" || calls.Load() != 3 {
		t.Fatal("key not usable at cooldown expiry", result, calls.Load(), err)
	}
	if state := readStateFile(t, p.statePath).Accounts["claude"]; state.State != "active" {
		t.Fatal("expired credit cooldown not cleared by success", state)
	}
}
