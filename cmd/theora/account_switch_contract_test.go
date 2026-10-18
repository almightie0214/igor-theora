package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func caseFileProviderSwitchesOnExhausted(t *testing.T) {
	t.Parallel()
	for _, explicit := range []bool{true, false} {
		t.Run(fmt.Sprint(explicit), func(t *testing.T) {
			var calls []string
			var p *fileProvider
			first := true
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
				calls = append(calls, key)
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), "same-question") || !strings.Contains(string(body), "fake-model") || r.Header.Get("session_id") != "same-key" {
					t.Error("switch changed the request", string(body))
				}
				if key == "codex" && first {
					first = false
					if explicit {
						writeFullWindow(w, "codex", p.now().Add(time.Hour))
					}
					w.WriteHeader(429)
					fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
					return
				}
				sendCompleted(w)
			}))
			defer srv.Close()
			p = newAccountProvider(t, "codex", srv.URL)
			for _, key := range []string{"codex", "codex-2"} {
				switchClient(p, key, srv.URL, nil)
			}
			assertSwitchSuccess(t, p)
			assertSwitchSuccess(t, p)
			want := []string{"codex", "codex-2", "codex-2"}
			if !explicit {
				want[2] = "codex"
			}
			assertAccountCalls(t, calls, want)
			state := readStateFile(t, p.statePath)
			if state.Accounts["codex"].State == "exhausted" || state.Accounts["codex"].Until != "" || state.Accounts[want[2]].State != "active" {
				t.Fatal("usage stop wrote a cooldown or lost the active state", state)
			}
			if !explicit {
				return
			}
			reset := p.now().Add(time.Hour)
			p.now = func() time.Time { return reset }
			assertSwitchSuccess(t, p)
			assertAccountCalls(t, calls, []string{"codex", "codex-2", "codex-2", "codex"})
		})
	}
}

func caseFileProviderSwitchesOnRejected(t *testing.T) {
	t.Parallel()
	for _, refresh := range []bool{false, true} {
		t.Run(fmt.Sprint(refresh), func(t *testing.T) { checkRejectedSwitch(t, refresh) })
	}
}

func assertAccountCalls(t *testing.T, got, want []string) {
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("accounts called %v, want %v", got, want)
	}
}

func assertSwitchSuccess(t *testing.T, p *fileProvider) {
	result, err := p.Complete(context.Background(), switchRequest())
	if err != nil || result.Status != "completed" {
		t.Fatal("same request did not succeed", result, err)
	}
}

func checkRejectedSwitch(t *testing.T, refresh bool) {
	var calls []string
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/token" {
			w.WriteHeader(503)
			return
		}
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if key == "codex" {
			w.WriteHeader(400)
			fmt.Fprint(w, "A rejected")
			return
		}
		sendCompleted(w)
	}))
	defer srv.Close()
	p := newAccountProvider(t, "codex", srv.URL)
	if refresh {
		writeProviderLogin(t, p.files["codex"].path, "codex", "codex", p.now().Add(-time.Minute), p.now().Add(time.Hour))
	}
	for _, key := range []string{"codex", "codex-2"} {
		switchClient(p, key, srv.URL, nil)
	}
	assertSwitchSuccess(t, p)
	assertSwitchSuccess(t, p)
	want := []string{"codex", "codex-2", "codex-2"}
	if refresh {
		want = want[1:]
	}
	assertAccountCalls(t, calls, want)
	if readStateFile(t, p.statePath).Accounts["codex"].State != "rejected" {
		t.Fatal("A not rejected")
	}
	project := filepath.Dir(filepath.Dir(p.dir))
	p = newFileProviderAt(project, nil, p.now)
	p.wake = "invalid-test-address"
	p.latest = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	for _, key := range []string{"codex", "codex-2"} {
		if key == "codex-2" {
			p.files[key] = &providerFile{path: filepath.Join(p.dir, "codex-auth-2.json")}
		}
		if _, err := p.loadClient("codex", p.files[key]); err != nil {
			t.Fatal(err)
		}
		p.files[key].checked = p.now()
		switchClient(p, key, srv.URL, nil)
	}
	assertSwitchSuccess(t, p)
	if refresh {
		assertAccountCalls(t, calls, []string{"codex-2", "codex-2", "codex-2"})
		if !reflect.DeepEqual(paths, []string{"/token", "/model", "/model", "/token", "/model"}) {
			t.Fatal("refresh not retried after restart", paths)
		}
	} else {
		assertAccountCalls(t, calls, []string{"codex", "codex-2", "codex-2", "codex", "codex-2"})
	}
}

func sendCompleted(w http.ResponseWriter) {
	fmt.Fprint(w, "event: response.completed\ndata: {\"response\":{\"status\":\"completed\"}}\n\n")
}

func switchClient(p *fileProvider, key, endpoint string, decode func(io.Reader) (codex.Response, error)) {
	file := p.files[key]
	opts := codex.CodexOptions(file.auth)
	switch file.auth.Provider {
	case "xai":
		opts = codex.XAIOptions()
	case "claude":
		opts = claude.Options(file.auth)
	}
	opts.URL, opts.TokenURL = endpoint+"/model", endpoint+"/token"

	opts.QuotaURL = ""
	opts.Now = func() time.Time { return p.now() }
	opts.Wait = func(context.Context, time.Duration) error { return nil }
	opts.Decode = nil
	if decode != nil {
		opts.Decode = func(r io.Reader, _ codex.StreamObserver) (codex.Response, error) { return decode(r) }
	}
	opts.Logger = p.logger
	file.current = codex.NewClient(file.auth, opts)
}

func switchRequest() codex.Request {
	return codex.Request{Model: "fake-model", CacheKey: "same-key", RunID: "same-run", Items: []codex.Item{{Kind: "message", Role: "user", Text: "same-question"}}}
}
