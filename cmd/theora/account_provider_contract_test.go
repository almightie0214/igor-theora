package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/claude"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func newAccountProvider(t *testing.T, name, endpoint string) *fileProvider {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	p := newFileProvider(t.TempDir(), nil)
	p.wake = "invalid-test-address"
	p.latest = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	p.now = func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) }
	for _, n := range []int{2, 1} {
		key := accountKey(name, n)
		path := filepath.Join(p.dir, accountFileName(name, n, ".json"))
		writeProviderLogin(t, path, name, key, p.now().Add(24*time.Hour), p.now())
		if _, err := p.client(context.Background(), name); err != nil {
			t.Fatal(err)
		}
		file := p.files[key]
		opts := codex.CodexOptions(file.auth)
		if name == "xai" {
			opts = codex.XAIOptions()
		}
		if name == "claude" {
			opts = claude.Options(file.auth)
		}
		opts.URL, opts.QuotaURL, opts.TokenURL = endpoint+"/model", endpoint+"/quota", endpoint+"/token"
		opts.Now = p.now
		opts.Decode = func(r io.Reader, _ codex.StreamObserver) (codex.Response, error) {
			data, err := io.ReadAll(r)
			return codex.Response{Items: []codex.Item{{Kind: "text", Text: string(data)}}, Status: "completed"}, err
		}
		file.current = codex.NewClient(file.auth, opts)
	}
	return p
}

func rejectingProvider(t *testing.T) (*fileProvider, *[]string) {
	calls := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			_, _ = io.WriteString(w, `{}`)
			return
		}
		*calls = append(*calls, strings.TrimSuffix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-access"))
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, "rejected")
	}))
	t.Cleanup(srv.Close)
	p := newAccountProvider(t, "codex", srv.URL)
	for _, file := range p.files {
		if file.current == nil {
			continue
		}
		opts := codex.CodexOptions(file.auth)
		opts.URL, opts.CatalogURL, opts.QuotaURL = srv.URL+"/model", srv.URL+"/models", ""
		opts.Now = p.now
		file.current = codex.NewClient(file.auth, opts)
	}
	return p, calls
}

func assertRequestRejected(t *testing.T, p *fileProvider) {
	_, err := p.Complete(t.Context(), switchRequest())
	var rejected *codex.ErrProviderRejected
	if !errors.As(err, &rejected) {
		t.Fatal("request did not stop for rejection", err)
	}
}

func writeProviderOrder(t *testing.T, p *fileProvider, body string, stamp time.Time) {
	path := filepath.Join(p.dir, "accounts.json")
	writeTestFile(t, path, body)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

type delayedAccount struct {
	provider *fileProvider
	calls    chan string
	efforts  chan string
	release  chan struct{}
	stamp    time.Time
}

type accountReply struct {
	response codex.Response
	err      error
}

func newDelayedAccount(t *testing.T, kind string) delayedAccount {
	calls := make(chan string, 4)
	efforts := make(chan string, 4)
	release := make(chan struct{}, 1)
	var mu sync.Mutex
	count := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			fmt.Fprint(w, `{}`)
			return
		}
		var body struct {
			Reasoning struct{ Effort string } `json:"reasoning"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		count++
		first := count == 1
		mu.Unlock()
		efforts <- body.Reasoning.Effort
		calls <- r.Header.Get("Authorization")
		if first {
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			if kind == "failed" {
				fmt.Fprint(w, "event: response.failed\ndata: {\"response\":{\"error\":{\"code\":\"invalid_model\",\"message\":\"old rejection\"}}}\n\n")
				return
			}
			if kind == "completed" {
				sendCompleted(w)
				return
			}
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"old rejection"}}`)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"new rejection"}}`)
	}))
	t.Cleanup(func() {
		select {
		case release <- struct{}{}:
		default:
		}
		srv.Close()
	})
	p := newAccountProvider(t, "codex", srv.URL)
	if err := os.Remove(p.files["codex-2"].path); err != nil {
		t.Fatal(err)
	}
	file := p.files["codex"]
	opts := codex.CodexOptions(file.auth)
	opts.URL, opts.CatalogURL, opts.QuotaURL = srv.URL+"/model", srv.URL+"/models", ""
	opts.Now = p.now
	file.current = codex.NewClient(file.auth, opts)
	info, err := os.Stat(file.path)
	if err != nil {
		t.Fatal(err)
	}
	return delayedAccount{provider: p, calls: calls, efforts: efforts, release: release, stamp: info.ModTime()}
}

func awaitAccountCall(t *testing.T, calls <-chan string, want string) {
	select {
	case got := <-calls:
		if got != want {
			t.Fatalf("sent credential %q, want %q", got, want)
		}
	case <-contractContext(t).Done():
		t.Fatal("model request did not arrive")
	}
}

func checkAccountUse(t *testing.T, response codex.Response, stamp time.Time) {
	want := []codex.AuthUse{{File: "codex-auth.json", Stamp: stamp}}
	if !reflect.DeepEqual(response.AuthUses, want) {
		t.Fatalf("sent credential files = %v, want %v", response.AuthUses, want)
	}
}

func checkLateAccountRejection(t *testing.T, settings bool, kind string, newFirst bool) {
	f := newDelayedAccount(t, kind)
	p := f.provider
	r := newSettingsReader(quietLogger(), p.client)
	r.accept = p.applySettings
	valid := `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`
	putSettings(t, r, valid)
	_, oldVersion, err := r.reload(contractContext(t))
	if err != nil || oldVersion == 0 {
		t.Fatal("initial settings", oldVersion, err)
	}
	req := switchRequest()
	req.SettingsVersion = &oldVersion
	done := make(chan accountReply, 1)
	go func() {
		response, err := p.Complete(t.Context(), req)
		done <- accountReply{response, err}
	}()
	awaitAccountCall(t, f.calls, "Bearer codex-access")
	newVersion, newStamp := oldVersion, f.stamp
	if settings {
		putSettings(t, r, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"medium"}}}`)
		_, newVersion, err = r.reload(contractContext(t))
		if err != nil || newVersion <= oldVersion {
			t.Fatal("new settings were not applied", newVersion, err)
		}
	} else {
		newStamp = f.stamp.Add(time.Minute)
		writeProviderLogin(t, p.files["codex"].path, "codex", "new", p.now().Add(24*time.Hour), newStamp)
	}
	newReq := switchRequest()
	newReq.SettingsVersion = &newVersion
	stateStamp := time.Date(2001, 2, 3, 0, 0, 0, 0, time.UTC)
	if newFirst {
		checkNewAccountRejection(t, f, newReq, newStamp, settings)
	} else if err := os.Chtimes(p.statePath, stateStamp, stateStamp); err != nil {
		t.Fatal(err)
	}
	f.release <- struct{}{}
	var old accountReply
	select {
	case old = <-done:
	case <-contractContext(t).Done():
		t.Fatal("old request did not finish")
	}
	checkOldAccountRejection(t, old, f.stamp, kind)
	if !newFirst {
		checkFreshAccountAfterLate(t, f, newReq, newStamp, stateStamp, settings)
	}
	if state := p.state.Accounts["codex"]; state.State != "rejected" || !strings.Contains(state.Reason, "new rejection") || !p.files["codex"].deniedStamp.Equal(newStamp) {
		t.Fatal("late rejection overwrote the new rejection", state, p.files["codex"].deniedStamp)
	}
	assertRequestRejected(t, p)
	select {
	case got := <-f.calls:
		t.Fatal("unchanged version sent another request", got)
	default:
	}
}

func checkFreshAccountAfterLate(t *testing.T, f delayedAccount, req codex.Request, stamp, stateStamp time.Time, settings bool) {
	if state := f.provider.state.Accounts["codex"]; state.State == "rejected" {
		t.Fatal("stale rejection blocked the new request", state)
	}
	info, err := os.Stat(f.provider.statePath)
	if err != nil || !info.ModTime().Equal(stateStamp) {
		t.Fatal("stale rejection wrote account state before the new request", err)
	}
	checkNewAccountRejection(t, f, req, stamp, settings)
}

func checkOldAccountRejection(t *testing.T, old accountReply, stamp time.Time, kind string) {
	checkAccountUse(t, old.response, stamp)
	if kind == "failed" || kind == "completed" {
		if old.err != nil || old.response.Status != kind {
			t.Fatal("old response lost", old)
		}
		return
	}
	var rejected *codex.ErrProviderRejected
	if !errors.As(old.err, &rejected) {
		t.Fatal("old HTTP rejection lost", old)
	}
}

type refreshedAccountWire struct {
	kind             string
	entered, release chan struct{}
	sent             chan string
}

func (w *refreshedAccountWire) ServeHTTP(out http.ResponseWriter, req *http.Request) {
	if req.URL.Path == "/token" {
		fmt.Fprint(out, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
		return
	}
	var body struct{ Model string }
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		out.WriteHeader(400)
		return
	}
	auth := req.Header.Get("Authorization")
	w.sent <- body.Model + ":" + auth
	if body.Model == "second" && auth == "Bearer claude-access" {
		close(w.entered)
		select {
		case <-w.release:
		case <-req.Context().Done():
			return
		}
		out.WriteHeader(http.StatusUnauthorized)
		return
	}
	if auth == "Bearer new-access" {
		switch w.kind {
		case "failed":
			cacheRefreshReply(out, "refusal")
			return
		case "completed":
			cacheRefreshReply(out, "end_turn")
			return
		case "credit":
			out.WriteHeader(400)
			fmt.Fprint(out, `{"error":{"message":"credit balance is too low"}}`)
			return
		case "model":
			out.WriteHeader(400)
			fmt.Fprint(out, `{"error":{"message":"model is not supported"}}`)
			return
		}
	}
	out.WriteHeader(400)
	fmt.Fprint(out, `{"error":{"message":"rejected"}}`)
}

func accountRefreshedResult(t *testing.T, kind string) {
	wire := &refreshedAccountWire{kind: kind, entered: make(chan struct{}), release: make(chan struct{}), sent: make(chan string, 8)}
	server := httptest.NewServer(wire)
	t.Cleanup(server.Close)
	p := newAccountProvider(t, "claude", server.URL)
	designOK(t, os.Remove(p.files["claude-2"].path))
	file := p.files["claude"]
	opts := claude.Options(file.auth)
	opts.URL, opts.TokenURL, opts.QuotaURL, opts.Now = server.URL+"/model", server.URL+"/token", "", p.now
	file.current = codex.NewClient(file.auth, opts)
	ctx, cancel := context.WithCancel(contractContext(t))
	req := codex.Request{Provider: "claude", Model: "second", CacheKey: "second"}
	done := make(chan accountReply, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		response, err := p.Complete(ctx, req)
		done <- accountReply{response, err}
	}()
	t.Cleanup(func() { cancel(); <-finished })
	select {
	case <-wire.entered:
	case <-ctx.Done():
		t.Fatal("second request did not start")
	}
	awaitAccountCall(t, wire.sent, "second:Bearer claude-access")
	_, err := p.Complete(ctx, codex.Request{Provider: "claude", Model: "first", CacheKey: "first"})
	var rejected *codex.ErrProviderRejected
	if !errors.As(err, &rejected) || p.state.Accounts["claude"].State != "rejected" {
		t.Fatal("first request did not record rejection", err)
	}
	awaitAccountCall(t, wire.sent, "first:Bearer claude-access")
	close(wire.release)
	var reply accountReply
	select {
	case reply = <-done:
	case <-ctx.Done():
		t.Fatal("refreshed request did not finish")
	}
	awaitAccountCall(t, wire.sent, "second:Bearer new-access")
	checkRefreshedAccount(t, p, wire, reply)
}

func checkRefreshedAccount(t *testing.T, p *fileProvider, wire *refreshedAccountWire, reply accountReply) {
	want := map[string]string{"http": "rejected", "failed": "rejected", "credit": "exhausted", "model": "exhausted", "completed": "active"}[wire.kind]
	state := readStateFile(t, p.statePath).Accounts["claude"]
	if state.State != want || p.state.Accounts["claude"] != state {
		t.Fatal("new credential outcome was hidden by an older rejection", wire.kind, state, reply)
	}
	if want == "active" {
		if reply.err != nil || reply.response.Status != "completed" {
			t.Fatal("new credential success was lost", reply)
		}
		return
	}
	if want == "rejected" {
		info, err := os.Stat(p.files["claude"].path)
		designOK(t, err)
		if !p.files["claude"].deniedStamp.Equal(info.ModTime()) {
			t.Fatal("new rejection did not bind to refreshed credentials")
		}
	} else if state.Until != p.now().Add(time.Hour).Format(time.RFC3339) || !strings.HasPrefix(state.Reason, map[string]string{"credit": "credit: ", "model": "model_unsupported: "}[wire.kind]) {
		t.Fatal("new credential exhaustion was lost", state)
	}
	j := liveJudge{dir: p.dir, settings: &config.Judge{Provider: "claude", Model: "second"}, provider: p}
	if j.Ready() {
		t.Fatal("denied account was advertised as ready")
	}
	_, err := p.Complete(contractContext(t), codex.Request{Provider: "claude", Model: "second"})
	if err == nil {
		t.Fatal("denied account sent another request")
	}
	select {
	case call := <-wire.sent:
		t.Fatal("new credential outcome did not stop another send", call)
	default:
	}
}

func accountRejectedScreen(t *testing.T) {
	f, screen := newJudgeScreen(t)
	checkJudgeScreenBase(t, screen, true)
	f.block(t, "rejected")
	screen.changed(t)
	checkJudgeScreenChange(t, f, screen, false)
	f.provider.applySettings(f.provider.settingsVersion + 1)
	screen.changed(t)
	checkJudgeScreenChange(t, f, screen, true)
	before := screen.count.Load()
	f.provider.applySettings(f.provider.settingsVersion)
	screen.idle(t, before)

	f.block(t, "rejected")
	screen.changed(t)
	checkJudgeScreenChange(t, f, screen, false)
	file := f.provider.files["codex"]
	writeProviderLogin(t, file.path, "codex", "new", f.provider.now().Add(time.Hour), file.deniedStamp.Add(time.Minute))
	before = screen.count.Load()
	if f.live().Ready() || f.provider.state.Accounts["codex"].State != "rejected" {
		t.Fatal("read-only judge changed the rejected account")
	}
	screen.idle(t, before)
	if selected, _, _ := f.provider.nextAccount("codex", "cheap-model", nil, true); selected == nil {
		t.Fatal("role selection did not release changed credentials")
	}
	screen.changed(t)
	checkJudgeScreenChange(t, f, screen, true)
}

func accountLateTokenRejection(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	model := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			close(entered)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		model <- r.Header.Get("Authorization")
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)
	p := newAccountProvider(t, "codex", srv.URL)
	if err := os.Remove(p.files["codex-2"].path); err != nil {
		t.Fatal(err)
	}
	file := p.files["codex"]
	oldStamp := p.now().Add(-time.Hour)
	writeProviderLogin(t, file.path, "codex", "old", p.now().Add(-time.Minute), oldStamp)
	ctx := contractContext(t)
	done := make(chan accountReply, 1)
	go func() {
		response, err := p.Complete(ctx, switchRequest())
		done <- accountReply{response, err}
	}()
	select {
	case <-entered:
	case <-contractContext(t).Done():
		t.Fatal("token exchange did not start")
	}
	newStamp := p.now().Add(time.Hour)
	writeProviderLogin(t, file.path, "codex", "new", p.now().Add(time.Hour), newStamp)
	close(release)
	select {
	case old := <-done:
		var rejected *codex.ErrProviderRejected
		if !errors.As(old.err, &rejected) || rejected.Status != http.StatusUnauthorized || rejected.AuthRevision != "" {
			t.Fatal("token exchange outcome or absent model identity changed", old.err)
		}
	case <-contractContext(t).Done():
		t.Fatal("token exchange did not finish")
	}
	if state := p.state.Accounts["codex"]; state.State == "rejected" {
		t.Fatal("old token exchange blocked new credentials", state)
	}
	assertRequestRejected(t, p)
	awaitAccountCall(t, model, "Bearer new-access")
	if state := p.state.Accounts["codex"]; state.State != "rejected" || !file.deniedStamp.Equal(newStamp) {
		t.Fatal("new credentials did not stop after rejection", state)
	}
}

func settingsRealProviderAdmission(t *testing.T, kind string, settings bool) {
	f := newDelayedAccount(t, kind)
	h, _ := newHostFixture(t)
	h.provider = f.provider
	h.reader = newSettingsReader(quietLogger(), f.provider.client)
	h.reader.accept = f.provider.applySettings
	ctx, cancel := context.WithCancel(contractContext(t))
	putSettings(t, h.reader, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"},"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`)
	designOK(t, h.loadSettings(ctx))
	entry := hostEntry(t, "rejected-admission")
	hostSelectedTask(t, entry, "g")
	cfg := config.Default(entry.Path, config.DefaultRoles(entry.Path))
	deps, closeStore, err := h.build(ctx, cfg, quietLogger())
	designOK(t, err)
	deps.Provider, deps.Roles, deps.Reload = f.provider, h.settings.Roles, h.readSettings
	wakes := make(chan struct{}, 64)
	deps.AfterWake = func() {
		select {
		case wakes <- struct{}{}:
		default:
		}
	}
	e := engine.New(deps)
	t.Cleanup(func() {
		cancel()
		designOK(t, e.Leave(ctx))
		designOK(t, closeStore())
	})
	designOK(t, e.Tick(ctx))
	awaitAccountCall(t, f.calls, "Bearer codex-access")
	if got := <-f.efforts; got != "high" {
		t.Fatal("first run did not send the old role", got)
	}
	wantAuth, wantEffort := "Bearer new-access", "high"
	if settings {
		putSettings(t, h.reader, `{"roles":{"implementer":{"provider":"codex","model":"gpt-6.1-sol","effort":"medium"},"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`)
		wantAuth, wantEffort = "Bearer codex-access", "medium"
	} else {
		writeProviderLogin(t, f.provider.files["codex"].path, "codex", "new", f.provider.now().Add(24*time.Hour), f.stamp.Add(time.Hour))
	}
	designOK(t, h.loadSettings(ctx))
	designOK(t, e.Tick(ctx)) // Apply the observed change while the old HTTP request is held.
	f.release <- struct{}{}
	settingsAwaitNextRequest(t, ctx, e, f, wakes, wantAuth, wantEffort)
	settingsAwaitPause(t, ctx, e, entry.Path, deps.Store, wakes)
	putSettings(t, h.reader, `{broken`)
	if err := h.loadSettings(ctx); err == nil {
		t.Fatal("invalid settings were accepted")
	}
	designOK(t, e.Tick(ctx))
	designOK(t, e.Tick(ctx))
	task, err := deps.Store.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil || task.Status != graph.ReadyStatus {
		t.Fatal("unchanged or invalid settings admitted another run", task, err)
	}
	select {
	case got := <-f.calls:
		t.Fatal("unchanged or invalid settings sent another request", got)
	default:
	}
}

func settingsAwaitNextRequest(t *testing.T, ctx context.Context, e *engine.Engine, f delayedAccount, wakes <-chan struct{}, wantAuth, wantEffort string) {
	for {
		designOK(t, e.Tick(ctx))
		select {
		case got := <-f.calls:
			if got != wantAuth {
				t.Fatal("new request used the wrong account")
			}
			if effort := <-f.efforts; effort != wantEffort {
				t.Fatal("new request used the wrong role", effort)
			}
			return
		case <-wakes:
		case <-ctx.Done():
			t.Fatal("new settings never reached the real provider", ctx.Err())
		}
	}
}

func settingsAwaitPause(t *testing.T, ctx context.Context, e *engine.Engine, project string, s *store.Store, wakes <-chan struct{}) {
	for {
		designOK(t, e.Tick(ctx))
		state, err := readRunState(project)
		designOK(t, err)
		task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
		designOK(t, err)
		if raw := state["auth_paused"]; len(raw) > 0 && string(raw) != "null" && task.Status == graph.ReadyStatus {
			return
		}
		select {
		case <-wakes:
		case <-ctx.Done():
			t.Fatal("new rejection did not stop admission", ctx.Err())
		}
	}
}

func checkNewAccountRejection(t *testing.T, f delayedAccount, req codex.Request, stamp time.Time, settings bool) {
	response, err := f.provider.Complete(t.Context(), req)
	var rejected *codex.ErrProviderRejected
	if !errors.As(err, &rejected) || !strings.Contains(rejected.Body, "new rejection") {
		t.Fatal("new request did not reach the provider", response, err)
	}
	want := "Bearer new-access"
	if settings {
		want = "Bearer codex-access"
	}
	awaitAccountCall(t, f.calls, want)
	checkAccountUse(t, response, stamp)
}
