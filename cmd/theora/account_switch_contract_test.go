package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"io"
	"log/slog"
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
	watch, err := (&net.Dialer{}).DialContext(contractContext(t), "tcp", port.listener.Addr().String())
	designOK(t, err)
	defer watch.Close()
	if deadline, ok := contractDeadline(t); ok {
		designOK(t, watch.SetDeadline(deadline))
	}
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
		conn, err := (&net.Dialer{}).DialContext(contractContext(t), "tcp", port.listener.Addr().String())
		designOK(t, err)
		if deadline, ok := contractDeadline(t); ok {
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
				if !strings.Contains(string(body), "same-question") || !strings.Contains(string(body), "fake-model") || r.Header.Get("session_id") != "b7f06468dced375ec726a327f16fd99199f28485fd5338aa0c882dcdada6f078" {
					t.Error("switch changed the request", string(body))
				}
				if key == "codex" && first {
					first = false
					if explicit {
						writeFullWindow(w, "codex", p.now().Add(time.Hour))
						w.Header().Set("x-codex-primary-used-percent", "101")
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
	testHome(t)
	for _, refreshOnly := range []bool{false, true} {
		t.Run(fmt.Sprint("revision/refresh_only=", refreshOnly), func(t *testing.T) { checkRejectionRevision(t, refreshOnly) })
		t.Run(fmt.Sprint("late/refresh_only=", refreshOnly), func(t *testing.T) { checkLateRejectionRevision(t, refreshOnly) })
	}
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
	t.Helper()
	result, err := p.Complete(contractContext(t), switchRequest())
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
			w.WriteHeader(401)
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

func caseAccountFailureCause(t *testing.T) {
	for _, row := range []struct {
		code, state string
		status      int
	}{
		{"usage_limit_reached", "", 429}, {"rate_limit_exceeded", "", 0},
		{"insufficient_quota", "exhausted", 429}, {"credit_balance_exhausted", "exhausted", 429},
		{"organization_spend_limit_exceeded", "exhausted", 429}, {"project_spend_limit_exceeded", "exhausted", 429},
		{"organization_usage_limit_exceeded", "exhausted", 429}, {"insufficient_credits", "exhausted", 429},
		{"enforced_spend_limit_reached", "exhausted", 429}, {"usage_not_included", "rejected", 429},
		{"refusal", "", 400}, {"content_policy", "", 422}, {"", "", 404},
		{"context_length_exceeded", "", 0}, {"auth", "rejected", 401}, {"forbidden", "rejected", 403},
	} {
		for _, stream := range []bool{false, true} {
			if row.status == 0 && !stream || row.status == 401 && stream || row.status == 403 && stream {
				continue
			}
			for _, mode := range failureRequestModes(row.code, row.state, stream) {
				t.Run(fmt.Sprintf("%s/stream=%v/%s", row.code, stream, mode), func(t *testing.T) {
					checkAccountFailureCause(t, row.code, row.state, row.status, stream, mode)
				})
			}
		}
	}
}

func failureRequestModes(code, state string, stream bool) []string {
	modes := []string{"role"}
	if state != "exhausted" {
		return modes
	}
	modes = append(modes, "judge", "refresh")
	if code == "insufficient_quota" {
		kind := "empty hook"
		if stream {
			kind = "empty stream"
		}
		for _, mode := range []string{"role", "judge", "refresh"} {
			modes = append(modes, kind+" "+mode)
		}
	}
	return modes
}

func failureCauseReply(w http.ResponseWriter, code, mode string, status int, stream bool) {
	message := "original failure"
	if strings.HasPrefix(mode, "empty") {
		message = ""
	}
	if stream {
		fmt.Fprintf(w, "event: response.failed\ndata: {\"response\":{\"status\":\"failed\",\"error\":{\"code\":%q,\"message\":%q}}}\n\n", code, message)
		return
	}
	w.WriteHeader(status)
	if !strings.HasPrefix(mode, "empty hook") {
		fmt.Fprintf(w, `{"error":{"code":%q,"message":%q}}`, code, message)
	}
}

func checkAccountFailureCause(t *testing.T, code, state string, status int, stream bool, mode string) {
	var calls []string
	refuse := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
		calls = append(calls, key)
		if key != "codex" || !refuse {
			sendCompleted(w)
			return
		}
		failureCauseReply(w, code, mode, status, stream)
	}))
	defer srv.Close()
	p := newFailureCauseProvider(t, srv.URL, state == "exhausted" || status == 401)
	if strings.HasPrefix(mode, "empty hook") {
		file := p.files["codex"]
		opts := codex.CodexOptions(file.auth)
		opts.URL, opts.NoRefresh = srv.URL+"/model", true
		opts.Limit = func(http.Header, []byte) error { return &codex.ErrCreditExhausted{} }
		file.current = codex.NewClient(file.auth, opts)
	}
	ctx, req := failureCauseRequest(t, p, mode)
	resp, err := p.Complete(ctx, req)
	if strings.HasSuffix(mode, "judge") || req.Refresh {
		if accountOutcome(resp, err, p.now()).State != "exhausted" {
			t.Fatal("special request lost credit failure", resp, err)
		}
	} else {
		assertFailureDestination(t, resp, err, calls, code)
	}
	got := readStateFile(t, p.statePath).Accounts["codex"]
	if got.State != state {
		t.Fatal("failure persisted with wrong scope", got)
	}
	if state == "exhausted" && (!strings.HasPrefix(got.Reason, "credit:") || got.Until != "") {
		t.Fatal("credit failure was not held indefinitely", got)
	}
	refuse = false
	resp, err = p.Complete(contractContext(t), switchRequest())
	want := "codex"
	if state != "" {
		want = "codex-2"
	}
	if err != nil || resp.Account != want {
		t.Fatal("next request inherited request-local failure or lost durable stop", resp, err)
	}
	if state == "exhausted" {
		checkCreditDurability(t, p, srv.URL)
	}
}

func failureCauseRequest(t *testing.T, p *fileProvider, mode string) (context.Context, codex.Request) {
	t.Helper()
	ctx, req := contractContext(t), switchRequest()
	req.Provider = "codex"
	if strings.HasSuffix(mode, "judge") {
		ctx = context.WithValue(ctx, judgeRequestKey{}, true)
	}
	if strings.HasSuffix(mode, "refresh") {
		req.Refresh = true
		p.state.CacheKeys[req.CacheKey] = accountCache{Account: "codex", Model: req.Model, At: p.now()}
	}
	return ctx, req
}

func assertFailureDestination(t *testing.T, resp codex.Response, err error, calls []string, code string) {
	t.Helper()
	wantStatus, wantAccount := "completed", "codex-2"
	if code == "context_length_exceeded" {
		wantStatus, wantAccount = "failed", "codex"
	}
	if err != nil || !reflect.DeepEqual([]string{resp.Status, resp.Account}, []string{wantStatus, wantAccount}) {
		t.Fatal("unexpected selection", resp, err, calls)
	}
}

func newFailureCauseProvider(t *testing.T, endpoint string, apiKey bool) *fileProvider {
	p := newAccountProvider(t, "codex", endpoint)
	for _, key := range []string{"codex", "codex-2"} {
		if apiKey {
			file := &providerFile{path: p.files[key].path}
			p.files[key] = file
			writeTestFile(t, file.path, fmt.Sprintf(`{"provider":"codex","api_key":%q}`, key))
			_, err := p.loadClient("codex", file)
			designOK(t, err)
		}
		file := p.files[key]
		opts := codex.CodexOptions(file.auth)
		opts.URL, opts.Now, opts.NoRefresh, opts.QuotaURL = endpoint+"/model", p.now, true, ""
		file.current = codex.NewClient(file.auth, opts)
	}
	return p
}

func caseRequestRejectionScope(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			var calls []string
			refuseAll := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				key := strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access")
				var body struct{ Model string }
				_ = json.NewDecoder(r.Body).Decode(&body)
				calls = append(calls, key+"/"+body.Model)
				if body.Model == "second" && !refuseAll {
					sendCompleted(w)
				} else if stream {
					fmt.Fprint(w, "event: response.failed\ndata: {\"response\":{\"status\":\"failed\",\"error\":{\"code\":\"refusal\",\"message\":\"original refusal\"}}}\n\n")
				} else {
					w.WriteHeader(400)
					fmt.Fprint(w, "original refusal")
				}
			}))
			defer srv.Close()
			p := newFailureCauseProvider(t, srv.URL, false)
			var logs bytes.Buffer
			p.logger = slog.New(slog.NewJSONHandler(&logs, nil))
			req := switchRequest()
			req.Model = "first"
			req.Fallback = []codex.Target{{Provider: "codex", Model: "second"}}
			resp, err := p.Complete(contractContext(t), req)
			if err != nil || resp.Account != "codex" || resp.Model != "second" {
				t.Fatal("request rejection blocked another model", resp, err)
			}
			assertAccountCalls(t, calls, []string{"codex/first", "codex-2/first", "codex/second"})
			if !strings.Contains(logs.String(), `"msg":"provider account switch"`) || !strings.Contains(logs.String(), `"msg":"provider model switch"`) || strings.Count(logs.String(), `"reason":"request"`) != 2 {
				t.Fatal("switch reason did not preserve request scope", logs.String())
			}
			refuseAll = true
			for _, identity := range []struct{ cache, run string }{{req.CacheKey, req.RunID}, {"other-cache", "other-run"}} {
				req.CacheKey, req.RunID = identity.cache, identity.run
				before := mustJSON(t, readStateFile(t, p.statePath).Accounts)
				calls = nil
				resp, err = p.Complete(contractContext(t), req)
				if stream {
					if err != nil || resp.Status != "failed" {
						t.Fatal("all-request refusal lost failed response", resp, err)
					}
					err = codex.FailedResponseError(resp)
				}
				var rejected *codex.ErrRequestRejected
				if !errors.As(err, &rejected) || !strings.Contains(rejected.Body, "original refusal") {
					t.Fatal("all-request refusal lost original failure", resp, err)
				}
				assertAccountCalls(t, calls, []string{"codex/first", "codex-2/first", "codex/second", "codex-2/second"})
				if !bytes.Equal(before, mustJSON(t, readStateFile(t, p.statePath).Accounts)) {
					t.Fatal("request refusal changed persisted account state")
				}
			}
		})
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
		name, provider string
		status         int
		code           string
	}{
		{"credit", "coral", 429, "insufficient_credits"}, {"model", "coral", 404, "model_retired"},
		{"tokenharbor credit", "tokenharbor", 402, "unknown_stop"},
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
				if key == tc.provider || key == tc.provider+"-2" {
					w.WriteHeader(tc.status)
					fmt.Fprintf(w, `{"error":{"code":%q}}`, tc.code)
					return
				}
				sendCompleted(w)
			}))
			defer srv.Close()
			p := newAccountProvider(t, "codex", srv.URL)
			for n := 1; n <= 2; n++ {
				key := accountKey(tc.provider, n)
				path := filepath.Join(p.dir, accountFileName(tc.provider, n, ".json"))
				writeTestFile(t, path, fmt.Sprintf(`{"provider":%q,"api_key":%q}`, tc.provider, key))
				p.files[key] = &providerFile{path: path}
				if _, err := p.loadClient(tc.provider, p.files[key]); err != nil {
					t.Fatal(err)
				}
				opts := providerOptions(tc.provider, p.files[key].auth)
				opts.URL = srv.URL + "/model"
				p.files[key].current = codex.NewClient(p.files[key].auth, opts)
			}
			req := switchRequest()
			req.Provider = tc.provider
			req.Fallback = []codex.Target{{Provider: tc.provider, Model: "other", Effort: "high"}, {Provider: "codex", Model: "last", Effort: "high"}}
			for i := 0; i < 2; i++ {
				resp, err := p.Complete(contractContext(t), req)
				if err != nil || resp.Provider != "codex" || resp.Account != "codex" || resp.Model != "last" || resp.Status != "completed" {
					t.Fatal(resp, err)
				}
			}
			assertAccountCalls(t, calls, []string{tc.provider, tc.provider + "-2", "codex-access", "codex-access"})
			for _, key := range []string{tc.provider, tc.provider + "-2"} {
				a := p.state.Accounts[key]
				wantUntil := ""
				if tc.name == "model" {
					wantUntil = p.now().Add(time.Hour).Format(time.RFC3339)
				}
				if a.State != "exhausted" || a.Until != wantUntil {
					t.Fatal(key, a)
				}
			}
		})
	}
}
