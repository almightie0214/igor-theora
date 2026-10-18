package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

// Observe the state synchronously at the switch INFO record, before wake I/O.
type accountLogSink func([]byte)

func (sink accountLogSink) Write(data []byte) (int, error) {
	sink(data)
	return len(data), nil
}

func checkStateSwitch(t *testing.T) {
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := listener.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var p *fileProvider
	logged, woke := false, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Model denial is the exhaustion that still writes accounts.state.
		if r.Header.Get("Authorization") == "Bearer codex-access" {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"detail":"The 'm' model is not supported when using Codex with a ChatGPT account."}`)
			return
		}
		conn, err := listener.Accept()
		if err != nil {
			t.Error("switch did not connect to injected wake", err)
		} else {
			conn.Close()
			woke = true
		}
		if !logged || readStateFile(t, p.statePath).Accounts["codex"].State != "exhausted" {
			t.Error("wake preceded file write and INFO")
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p = newAccountProvider(t, "codex", srv.URL)
	p.wake = listener.Addr().String()
	p.logger = slog.New(slog.NewJSONHandler(accountLogSink(func(data []byte) {
		if strings.Contains(string(data), `"msg":"provider account switch"`) {
			state := readStateFile(t, p.statePath)
			if state.Accounts["codex"].State != "exhausted" || state.Accounts["codex"].Until != p.now().Add(time.Hour).Format(time.RFC3339) || !slices.Contains(state.CacheKeys["same-key"].SwitchedProviders, "codex") || state.CacheKeys["same-key"].Account != "codex-2" {
				t.Error("switch log preceded state write", state)
			}
			logged = true
		}
	}), nil))
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	assertSwitchSuccess(t, p)
	if !logged || !woke {
		t.Fatal("switch observation missing")
	}
	before := readStateFile(t, p.statePath)
	project := filepath.Dir(filepath.Dir(p.dir))
	p = newFileProviderAt(project, nil, p.now)
	after := readStateFile(t, p.statePath)
	if len(after.Accounts) != 1 || after.Accounts["codex"] != before.Accounts["codex"] || !reflect.DeepEqual(after.CacheKeys["same-key"], before.CacheKeys["same-key"]) {
		t.Fatal("actual restart did not retain only exhaustion and cache", after)
	}
}

func TestAccountSwitchWriteFailure(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer codex-access" {
			w.WriteHeader(400)
			fmt.Fprint(w, "A rejected")
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p := newAccountProvider(t, "codex", srv.URL)
	var logs bytes.Buffer
	p.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	// A directory at the destination forces a portable rename failure.
	writeTestFile(t, filepath.Join(p.statePath, "keep"), "unchanged")
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	assertSwitchSuccess(t, p)
	if !strings.Contains(logs.String(), "write accounts state") || !strings.Contains(logs.String(), `"level":"WARN"`) {
		t.Fatal("write failure was not warned", logs.String())
	}
	if readFileString(t, filepath.Join(p.statePath, "keep")) != "unchanged" {
		t.Fatal("write failure changed destination")
	}
}

func TestFileProviderConnectionError(t *testing.T) {
	t.Parallel()
	calls := 0
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		sendCompleted(w)
	}))
	defer b.Close()
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	a.Close() // Only A's injected model endpoint is unavailable.
	p := newAccountProvider(t, "codex", b.URL)
	switchClient(p, "codex", a.URL, nil)
	switchClient(p, "codex-2", b.URL, nil)
	_, err := p.Complete(context.Background(), switchRequest())
	if !errors.Is(err, codex.ErrProviderUnavailable) || calls != 0 || len(readStateFile(t, p.statePath).Accounts) != 0 {
		t.Fatal("connection failure switched or changed account state", calls, err)
	}
}

func TestFileProviderLateResult(t *testing.T) {
	t.Parallel()
	var p *fileProvider
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if key == "codex" {
			// A is still in flight while a later request chooses and exhausts B.
			writeProviderOrder(t, p, `{"codex":["codex-2","codex"]}`, p.now())
			_, err := p.Complete(context.Background(), codex.Request{CacheKey: "later-key"})
			var exhausted *codex.ErrAccountExhausted
			if !errors.As(err, &exhausted) {
				t.Error("nested request not exhausted", err)
			}
			w.WriteHeader(400)
			fmt.Fprint(w, "late A rejection")
			return
		}
		w.Header().Set("x-codex-primary-used-percent", "100")
		w.Header().Set("x-codex-primary-window-minutes", "300")
		w.Header().Set("x-codex-primary-reset-at", fmt.Sprint(p.now().Add(time.Hour).Unix()))
		w.WriteHeader(429)
		fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
	}))
	defer srv.Close()
	p = newAccountProvider(t, "codex", srv.URL)
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	// Start on A; the synchronous encode hook marks it unavailable to the nested
	// request, before any network I/O occurs.
	file := p.files["codex"]
	opts := codex.CodexOptions(file.auth)
	opts.URL, opts.Now, opts.QuotaURL = srv.URL+"/model", p.now, ""
	opts.Encode = func(req codex.Request) ([]byte, error) {
		p.mu.Lock()
		p.state.Accounts["codex"] = accountState{State: "exhausted", Until: p.now().Add(time.Hour).Format(time.RFC3339)}
		p.mu.Unlock()
		return []byte(`{}`), nil
	}
	file.current = codex.NewClient(file.auth, opts)
	_, err := p.Complete(context.Background(), switchRequest())
	// B's 100% window from the nested request is shared memory: the outer
	// request skips B without sending and reports that window's reset.
	var exhausted *codex.ErrAccountExhausted
	if !errors.As(err, &exhausted) || !exhausted.Until.Equal(p.now().Add(time.Hour)) {
		t.Fatal("late A result replaced B usage block", err)
	}
	state := readStateFile(t, p.statePath)
	if _, written := state.Accounts["codex-2"]; state.Accounts["codex"].State != "rejected" || written {
		t.Fatal("late result attached to wrong account", state)
	}
	assertAccountCalls(t, calls, []string{"codex", "codex-2"})
}

func TestAccountSwitchDoesNotRepeat(t *testing.T) {
	t.Parallel()
	var p *fileProvider
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if key == "codex" {
			w.WriteHeader(429)
			// The supplied reset has already elapsed. Never retry A in this call.
			fmt.Fprintf(w, `{"error":{"type":"usage_limit_reached","resets_at":%d}}`, p.now().Add(-time.Second).Unix())
		} else {
			w.WriteHeader(400)
			fmt.Fprint(w, "B rejected")
		}
	}))
	defer srv.Close()
	p = newAccountProvider(t, "codex", srv.URL)
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	_, err := p.Complete(context.Background(), switchRequest())
	// A's usage stop is transient (no window), so the block has no known time.
	var exhausted *codex.ErrAccountExhausted
	if !errors.As(err, &exhausted) || !exhausted.Until.IsZero() {
		t.Fatal("usage block lost behind the last rejection", err)
	}
	assertAccountCalls(t, calls, []string{"codex", "codex-2"})
}
