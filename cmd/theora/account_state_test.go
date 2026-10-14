package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func readStateFile(t *testing.T, path string) accountsState {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state accountsState
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	if state.Accounts == nil || state.CacheKeys == nil {
		t.Fatal("state maps missing", string(data))
	}
	return state
}

func TestAccountsStateFile(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	project := t.TempDir()
	path := filepath.Join(project, ".theora", "data", "accounts.state")
	saved := accountsState{
		Accounts: map[string]accountState{
			"codex":   {State: "active", At: now},
			"codex-2": {State: "exhausted", Until: now.Add(time.Hour).Format(time.RFC3339), Reason: "model_unsupported: m", At: now},
			"codex-3": {State: "rejected", Reason: "bad request", At: now},
			// Usage exhaustion from before §17.39 is judged from quotas now.
			"codex-4": {State: "exhausted", Until: now.Add(time.Hour).Format(time.RFC3339), Reason: "limit", At: now},
			"xai":     {State: "exhausted", Until: now.Add(-time.Second).Format(time.RFC3339), At: now},
			"xai-2":   {State: "exhausted", Until: now.Format(time.RFC3339), At: now},
			"claude":  {State: "exhausted", Until: "invalid", At: now},
		},
		CacheKeys: map[string]accountCache{
			"recent":   {Account: "codex", Switched: true, At: now},
			"old":      {Account: "codex-2", At: now.Add(-7*24*time.Hour - time.Second)},
			"boundary": {Account: "claude", At: now.Add(-7 * 24 * time.Hour)},
		},
	}
	if err := writeAccountState(path, saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// SameFile loads file IDs lazily on Windows; load the old identity before
	// replacing the destination so it cannot be resolved to the new file.
	if !os.SameFile(before, before) {
		t.Fatal("cannot read original file identity")
	}
	p := newFileProviderAt(project, nil, func() time.Time { return now })
	state := readStateFile(t, path)
	want := accountsState{
		Accounts:  map[string]accountState{"codex-2": saved.Accounts["codex-2"]},
		CacheKeys: map[string]accountCache{"recent": saved.CacheKeys["recent"], "boundary": saved.CacheKeys["boundary"]},
	}
	if !reflect.DeepEqual(state, want) {
		t.Fatal("restart did not filter accounts and aged cache keys", state)
	}
	if !reflect.DeepEqual(p.state, state) {
		t.Fatal("memory and disk disagree", p.state)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(before, after) {
		t.Fatal("restart wrote in place instead of replacing the file")
	}
	// Windows reports 0666 even after Chmod(0600), as in the auth file tests.
	if perm := after.Mode().Perm(); perm != 0600 && perm != 0666 {
		t.Fatalf("state permissions %o", perm)
	}
	checkStateWrites(t, p, now)
	checkStateAtomicFailure(t, p)
	t.Run("actual-switch", checkStateSwitch)
}

func checkStateWrites(t *testing.T, p *fileProvider, now time.Time) {
	// The next changed request removes a record that has now aged past 7 days.
	p.now = func() time.Time { return now.Add(time.Second) }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()
	writeProviderLogin(t, p.files["codex"].path, "codex", "codex", now.Add(time.Hour), now)
	connectReasoningClient(t, p, "codex", srv.URL)
	req := codex.Request{Model: "fake-model", CacheKey: "first-request", RunID: "run"}
	result, err := p.Complete(context.Background(), req)
	if err != nil || result.Status != "completed" {
		t.Fatal(result, err)
	}
	state := readStateFile(t, p.statePath)
	if _, exists := state.CacheKeys["boundary"]; exists {
		t.Fatal("write kept a cache record older than 7 days")
	}
	cache := state.CacheKeys[req.CacheKey]
	if !reflect.DeepEqual(cache, accountCache{Account: "codex", Model: req.Model, Accounts: map[string]string{"codex": "codex"}, SwitchedProviders: []string{}, At: now.Add(time.Second)}) || state.Accounts["codex"].State != "active" {
		t.Fatal("request state was not persisted", state)
	}
	// Pin the file's timestamp to make even rapid redundant writes observable.
	stamp := now.Add(-time.Hour)
	if err := os.Chtimes(p.statePath, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(p.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, before) {
		t.Fatal("cannot read original file identity")
	}
	p.now = func() time.Time { return now.Add(time.Minute) }
	if _, err := p.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(p.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("unchanged request rewrote state")
	}
	if got := readStateFile(t, p.statePath).CacheKeys[req.CacheKey].At; !got.Equal(now.Add(time.Second)) {
		t.Fatal("unchanged record refreshed its timestamp", got)
	}
}

func checkStateAtomicFailure(t *testing.T, p *fileProvider) {
	entries, err := os.ReadDir(filepath.Dir(p.statePath))
	if err != nil || len(entries) != 1 || entries[0].Name() != "accounts.state" {
		t.Fatal("successful writes left temporary files", entries, err)
	}
	// Invalid time cannot be encoded. The previous state must remain intact
	// and the partial temporary file must be removed, not installed.
	before := readFileString(t, p.statePath)
	state := readStateFile(t, p.statePath)
	state.CacheKeys["invalid"] = accountCache{At: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}
	if err := writeAccountState(p.statePath, state); err == nil {
		t.Fatal("expected encoding failure")
	}
	if readFileString(t, p.statePath) != before {
		t.Fatal("failed write changed destination")
	}
	entries, err = os.ReadDir(filepath.Dir(p.statePath))
	if err != nil || len(entries) != 1 {
		t.Fatal("failed write left temporary file", entries, err)
	}
}

func TestAccountStateWriteFailure(t *testing.T) {
	t.Parallel()
	for _, rejected := range []bool{false, true} {
		t.Run(fmt.Sprint(rejected), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if rejected {
					w.WriteHeader(http.StatusBadRequest)
				}
				fmt.Fprint(w, "model-result")
			}))
			defer srv.Close()
			p := newAccountProvider(t, "codex", srv.URL)
			// A nonempty directory at the target forces rename to fail on every
			// platform without relying on user privileges or filesystem chmod.
			if err := os.MkdirAll(p.statePath, 0700); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(p.statePath, "keep"), "unchanged")
			var logs bytes.Buffer
			p.logger = slog.New(slog.NewJSONHandler(&logs, nil))
			result, err := p.Complete(context.Background(), codex.Request{CacheKey: "failing-write"})
			if rejected {
				var failure *codex.ErrProviderRejected
				if !errors.As(err, &failure) || failure.Status != 400 || failure.Body != "model-result" {
					t.Fatal("write failure changed model error", result, err)
				}
			} else if err != nil || result.Status != "completed" || result.Items[0].Text != "model-result" {
				t.Fatal("write failure changed success", result, err)
			}
			if !strings.Contains(logs.String(), `"level":"WARN"`) || !strings.Contains(logs.String(), "write accounts state") {
				t.Fatal("missing write warning", logs.String())
			}
			if readFileString(t, filepath.Join(p.statePath, "keep")) != "unchanged" {
				t.Fatal("rename failure damaged destination")
			}
			entries, err := os.ReadDir(filepath.Dir(p.statePath))
			if err != nil || len(entries) != 1 {
				t.Fatal("rename failure left temporary file", entries, err)
			}
		})
	}
}

func TestAccountStateInvalidJSON(t *testing.T) {
	t.Parallel()
	project := t.TempDir()
	path := filepath.Join(project, ".theora", "data", "accounts.state")
	writeTestFile(t, path, `{"cache_keys":`)
	var logs bytes.Buffer
	p := newFileProviderAt(project, slog.New(slog.NewJSONHandler(&logs, nil)), func() time.Time {
		return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	})
	if len(p.state.Accounts) != 0 || len(p.state.CacheKeys) != 0 || !strings.Contains(logs.String(), `"level":"WARN"`) {
		t.Fatal("invalid state was not ignored with warning", p.state, logs.String())
	}
}
