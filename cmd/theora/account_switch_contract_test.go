package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func caseJudgeAccountIsolation(t *testing.T) {
	for _, status := range []int{400, 401, 200} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls []string
			judge := true
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
				if judge && status != 200 {
					w.WriteHeader(status)
					fmt.Fprint(w, "judge refused")
					return
				}
				if judge {
					w.Header().Set("x-codex-primary-used-percent", "42")
					w.Header().Set("x-codex-primary-window-minutes", "300")
				}
				sendCompleted(w)
			}))
			defer srv.Close()
			p := newAccountProvider(t, "codex", srv.URL)
			for _, key := range []string{"codex", "codex-2"} {
				file := p.files[key]
				opts := codex.CodexOptions(file.auth)
				opts.URL, opts.Now, opts.NoRefresh = srv.URL, p.now, true
				file.current = codex.NewClient(file.auth, opts)
			}
			s := homeQuotaStore(t)
			p.useStore(context.Background(), s)
			p.saveAccountState()
			before := readFileString(t, p.statePath)
			ctx := context.WithValue(contractContext(t), judgeRequestKey{}, true)
			_, err := p.Complete(ctx, codex.Request{Provider: "codex", Model: "judge-model", RunID: "judge-run", CacheKey: "judge-cache"})
			if (err != nil) != (status != 200) {
				t.Fatal("unexpected judge result", err)
			}
			after, readErr := os.ReadFile(p.statePath)
			if readErr != nil || string(after) != before || len(p.state.Accounts) != 0 || len(p.state.CacheKeys) != 0 {
				t.Fatal("judge wrote account state", p.state, readErr)
			}
			if status == 200 {
				rows, err := s.Quotas(ctx)
				if err != nil || len(rows) != 1 || rows[0].Provider != "codex" || rows[0].Windows[0].UsedPercent != 42 {
					t.Fatal("judge quota lost", rows, err)
				}
			}
			judge = false
			resp, err := p.Complete(contractContext(t), codex.Request{Provider: "codex", Model: "role-model", CacheKey: "role-cache"})
			if err != nil || resp.Account != "codex" || !reflect.DeepEqual(calls, []string{"codex-access", "codex-access"}) {
				t.Fatal("judge refusal blocked role", resp, err, calls)
			}
		})
	}
}

func caseJudgeReadBoundary(t *testing.T) {
	port, err := openWakePort("127.0.0.1:0")
	designOK(t, err)
	wakes := make(chan struct{}, 4)
	var calls atomic.Int32
	port.judge = func() judgeReading {
		calls.Add(1)
		ready := true
		return judgeReading{Ready: &ready, Identity: "settings"}
	}
	go port.serve(func() { wakes <- struct{}{} })
	closed := false
	t.Cleanup(func() {
		if !closed {
			port.close()
		}
	})
	watch, err := net.Dial("tcp", port.listener.Addr().String())
	designOK(t, err)
	defer watch.Close()
	awaitSignal(t, wakes)
	port.mu.Lock()
	var watchDone <-chan struct{}
	for _, done := range port.clients {
		watchDone = done
	}
	port.mu.Unlock()
	if watchDone == nil {
		t.Fatal("watch connection not admitted")
	}
	for _, command := range []string{"?invalid\n", "?judge\n"} {
		conn, err := net.Dial("tcp", port.listener.Addr().String())
		designOK(t, err)
		if deadline, ok := t.Deadline(); ok {
			designOK(t, conn.SetDeadline(deadline))
		}
		awaitSignal(t, wakes)
		_, err = io.WriteString(conn, command)
		designOK(t, err)
		var result judgeReading
		designOK(t, json.NewDecoder(conn).Decode(&result))
		designOK(t, conn.Close())
		if command == "?invalid\n" && (result.Error == "" || result.Ready != nil) || command == "?judge\n" && (result.Error != "" || result.Ready == nil || !*result.Ready) {
			t.Fatal("invalid or valid query response", command, result)
		}
	}
	port.close()
	closed = true
	awaitSignal(t, watchDone)
	if calls.Load() != 1 {
		t.Fatal("invalid query invoked the provider", calls.Load())
	}
	var b [1]byte
	if _, err := watch.Read(b[:]); !errors.Is(err, io.EOF) {
		t.Fatal("watch was not closed when the port joined", err)
	}
}

type judgeListener struct {
	incoming chan net.Conn
	closed   chan struct{}
}

func (l *judgeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.incoming:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}
func (l *judgeListener) Close() error   { close(l.closed); return nil }
func (l *judgeListener) Addr() net.Addr { return &net.TCPAddr{} }

func caseJudgeReadJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		listener := &judgeListener{incoming: make(chan net.Conn), closed: make(chan struct{})}
		port := &wakePort{listener: listener, clients: make(map[net.Conn]chan struct{}), done: make(chan struct{})}
		entered, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
		released := false
		defer func() {
			if !released {
				close(release)
			}
		}()
		port.judge = func() judgeReading {
			close(entered)
			<-release
			close(finished)
			return judgeReading{Error: "stopped"}
		}
		go port.serve(func() {})
		client, server := net.Pipe()
		defer client.Close()
		listener.incoming <- server
		_, err := io.WriteString(client, "?judge\n")
		designOK(t, err)
		<-entered
		joined := make(chan struct{})
		go func() { port.close(); close(joined) }()
		synctest.Wait()
		select {
		case <-joined:
			t.Fatal("shutdown did not wait for the admitted query")
		default:
		}
		close(release)
		released = true
		<-joined
		<-finished
	})
}

func caseFileProviderSwitchesOnExhausted(t *testing.T) {
	testHome(t)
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
	t.Run("credential change clears only that account rejection", accountRejectedCredentials)
	t.Run("settings reset retains exhaustion and cache", accountRejectedReset)
	t.Run("rejection release updates judge screen", accountRejectedScreen)
	t.Run("sent credentials across account switches", accountSentUses)
	t.Run("late token exchange rejection", accountLateTokenRejection)
	t.Run("cancellation leaves account state", accountCanceledState)
	for _, kind := range []string{"http", "failed", "credit", "model", "completed"} {
		t.Run("refreshed concurrent result "+kind, func(t *testing.T) { accountRefreshedResult(t, kind) })
	}
	t.Run("late success keeps the new rejection", func(t *testing.T) {
		checkLateAccountRejection(t, false, "completed", true)
	})
	for _, kind := range []string{"http", "failed"} {
		for _, newFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("late credentials %s new first=%t", kind, newFirst), func(t *testing.T) {
				checkLateAccountRejection(t, false, kind, newFirst)
			})
		}
	}
	testHome(t)
	for _, refresh := range []bool{false, true} {
		t.Run(fmt.Sprint(refresh), func(t *testing.T) { checkRejectedSwitch(t, refresh) })
	}
}

func accountRejectedCredentials(t *testing.T) {
	p, calls := rejectingProvider(t)
	assertRequestRejected(t, p)
	assertRequestRejected(t, p)
	assertAccountCalls(t, *calls, []string{"codex", "codex-2"})
	file := p.files["codex"]
	stamp := file.deniedStamp.Add(time.Minute)
	writeProviderLogin(t, file.path, "codex", "codex", p.now().Add(24*time.Hour), stamp)
	refresh := switchRequest()
	refresh.Provider, refresh.Refresh = "codex", true
	if _, err := p.Complete(t.Context(), refresh); !errors.Is(err, codex.ErrRefreshSkipped) {
		t.Fatal("Refresh retried a rejected account", err)
	}
	assertAccountCalls(t, *calls, []string{"codex", "codex-2"})
	judge := context.WithValue(contractContext(t), judgeRequestKey{}, true)
	if _, err := p.Complete(judge, codex.Request{Provider: "codex", Model: "fake-model"}); !errors.Is(err, codex.ErrNotLoggedIn) {
		t.Fatal("judge released a rejected account", err)
	}
	if p.state.Accounts["codex"].State != "rejected" {
		t.Fatal("judge changed the rejected state", p.state.Accounts)
	}
	assertAccountCalls(t, *calls, []string{"codex", "codex-2"})
	assertRequestRejected(t, p)
	assertRequestRejected(t, p)
	assertAccountCalls(t, *calls, []string{"codex", "codex-2", "codex"})
	p.accountResult(t.Context(), "codex", "codex", "fake-model", codex.Response{Status: "completed"}, nil, p.settingsVersion)
	assertRequestRejected(t, p)
	assertAccountCalls(t, *calls, []string{"codex", "codex-2", "codex"})
}

func accountRejectedReset(t *testing.T) {
	for _, kind := range []string{"usage", "credit", "model_unsupported"} {
		t.Run(kind, func(t *testing.T) {
			p, calls := rejectingProvider(t)
			r := newSettingsReader(quietLogger(), p.client)
			r.accept = p.applySettings
			putSettings(t, r, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`)
			_, version, err := r.reload(contractContext(t))
			if err != nil || version == 0 {
				t.Fatal("initial settings", version, err)
			}
			assertRequestRejected(t, p)
			until := p.now().Add(time.Hour)
			delete(p.state.Accounts, "codex-2")
			if kind == "usage" {
				p.quotas["codex-2"] = codex.Quota{Windows: []codex.QuotaWindow{{Label: "5h", UsedPercent: 100, ResetsAt: until}}}
			} else {
				p.state.Accounts["codex-2"] = accountState{State: "exhausted", Reason: kind + ": blocked", Until: until.Format(time.RFC3339)}
			}
			state := p.state.Accounts["codex-2"]
			cache := p.state.CacheKeys["same-key"]
			quota := p.quotas["codex-2"]
			putSettings(t, r, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"medium"}}}`)
			_, next, err := r.reload(contractContext(t))
			if err != nil || next <= version {
				t.Fatal("new settings", next, err)
			}
			if p.state.Accounts["codex-2"] != state || !reflect.DeepEqual(p.quotas["codex-2"], quota) || !reflect.DeepEqual(p.state.CacheKeys["same-key"], cache) {
				t.Fatal("reset discarded exhaustion or cache")
			}
			_, err = p.Complete(t.Context(), switchRequest())
			var exhausted *codex.ErrAccountExhausted
			if !errors.As(err, &exhausted) {
				t.Fatal("reset removed the request backoff", err)
			}
			assertAccountCalls(t, *calls, []string{"codex", "codex-2", "codex"})
		})
	}
}

func accountSentUses(t *testing.T) {
	for _, second := range []string{"completed", "http", "failed", "usage"} {
		t.Run(second, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if second == "usage" && strings.Contains(r.Header.Get("Authorization"), "Bearer codex-access") {
					writeFullWindow(w, "codex", time.Date(2030, 1, 1, 1, 0, 0, 0, time.UTC))
					w.WriteHeader(http.StatusTooManyRequests)
					fmt.Fprint(w, `{"error":{"type":"usage_limit_reached"}}`)
					return
				}
				if strings.Contains(r.Header.Get("Authorization"), "codex-2-access") {
					switch second {
					case "completed":
						sendCompleted(w)
						return
					case "failed":
						fmt.Fprint(w, "event: response.failed\ndata: {\"response\":{\"error\":{\"code\":\"invalid_model\",\"message\":\"denied\"}}}\n\n")
						return
					}
				}
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error":{"message":"denied"}}`)
			}))
			defer srv.Close()
			p := newAccountProvider(t, "codex", srv.URL)
			var want []codex.AuthUse
			for _, key := range []string{"codex", "codex-2"} {
				switchClient(p, key, srv.URL, nil)
				info, err := os.Stat(p.files[key].path)
				if err != nil {
					t.Fatal(err)
				}
				want = append(want, codex.AuthUse{File: filepath.Base(p.files[key].path), Stamp: info.ModTime()})
			}
			response, err := p.Complete(t.Context(), switchRequest())
			if second == "usage" {
				var exhausted *codex.ErrAccountExhausted
				if !errors.As(err, &exhausted) {
					t.Fatal("usage stop was lost", response, err)
				}
			} else if second == "http" && err == nil || second != "http" && err != nil || second != "http" && response.Status != second {
				t.Fatal("unexpected account result", response, err)
			}
			if !reflect.DeepEqual(response.AuthUses, want) {
				t.Fatal("account use list did not match actual sends", response.AuthUses, want)
			}
		})
	}
}

func accountCanceledState(t *testing.T) {
	f := newDelayedAccount(t, "http")
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	done := make(chan accountReply, 1)
	go func() {
		response, err := f.provider.Complete(ctx, switchRequest())
		done <- accountReply{response, err}
	}()
	awaitAccountCall(t, f.calls, "Bearer codex-access")
	cancel()
	select {
	case reply := <-done:
		if !errors.Is(reply.err, context.Canceled) {
			t.Fatal("canceled request returned the wrong error", reply.err)
		}
		if state := f.provider.state.Accounts["codex"]; state.State == "rejected" || state.State == "exhausted" {
			t.Fatal("canceled request changed the account", state)
		}
	case <-contractContext(t).Done():
		t.Fatal("canceled request did not finish")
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
	project := p.project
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

func caseCoralChain(t *testing.T) {
	testHome(t)
	for _, tc := range []struct {
		name   string
		status int
		code   string
	}{
		{"credit", 429, "insufficient_credits"}, {"model", 404, "model_retired"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				calls = append(calls, key)
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), "same-question") {
					t.Error("request changed")
				}
				if key == "coral" || key == "coral-2" {
					w.WriteHeader(tc.status)
					fmt.Fprintf(w, `{"error":{"code":%q}}`, tc.code)
					return
				}
				sendCompleted(w)
			}))
			defer srv.Close()
			p := newAccountProvider(t, "codex", srv.URL)
			for n := 1; n <= 2; n++ {
				key := accountKey("coral", n)
				path := filepath.Join(p.dir, accountFileName("coral", n, ".json"))
				writeTestFile(t, path, fmt.Sprintf(`{"provider":"coral","api_key":%q}`, key))
				p.files[key] = &providerFile{path: path}
				if _, err := p.loadClient("coral", p.files[key]); err != nil {
					t.Fatal(err)
				}
				opts := providerOptions("coral", p.files[key].auth)
				opts.URL = srv.URL + "/model"
				p.files[key].current = codex.NewClient(p.files[key].auth, opts)
			}
			req := switchRequest()
			req.Provider = "coral"
			req.Fallback = []codex.Target{{Provider: "coral", Model: "other", Effort: "high"}, {Provider: "codex", Model: "last", Effort: "high"}}
			for i := 0; i < 2; i++ {
				resp, err := p.Complete(context.Background(), req)
				if err != nil || resp.Provider != "codex" || resp.Account != "codex" || resp.Model != "last" || resp.Status != "completed" {
					t.Fatal(resp, err)
				}
			}
			assertAccountCalls(t, calls, []string{"coral", "coral-2", "codex-access", "codex-access"})
			for _, key := range []string{"coral", "coral-2"} {
				a := p.state.Accounts[key]
				if a.State != "exhausted" || a.Until != p.now().Add(time.Hour).Format(time.RFC3339) {
					t.Fatal(key, a)
				}
			}
		})
	}
}
