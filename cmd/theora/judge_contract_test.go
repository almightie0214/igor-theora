package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func caseRunJudgeFailsOpen(t *testing.T) {
	testHome(t)
	root := t.TempDir()
	cfg := config.Default(root, filepath.Join(root, "roles"))
	judge := liveJudge{dir: settingsDir(), settings: judgeSettings(cfg.Judge)}
	if judge.settings.Provider != "typesafe" || judge.settings.Model != "jev-preview" {
		t.Fatalf("default judge: %+v", judge.settings)
	}
	name := settingsFileIn("typesafe-auth.json")
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"", `{"api_key":""}`, `{"api_key":"  "}`, `not-json-secret`} {
		if body != "" {
			writeTestFile(t, name, body)
		}
		if judge.Ready() {
			t.Fatalf("ready without a key: %q", body)
		}
	}
	if _, _, err := judge.Nouls(context.Background(), "s", nil); !errors.Is(err, engine.ErrJudgeOff) {
		t.Fatal("keyless Nouls", err)
	}
	writeTestFile(t, name, `{"api_key":"test-key"}`)
	first := judge.Revision()
	if !judge.Ready() || judgeClient(judge).Key != "test-key" || strings.Contains(first, "test-key") {
		t.Fatalf("key: %v %q", judge.Ready(), first)
	}
	writeTestFile(t, name, `{"api_key":"other-key"}`)
	if judge.Revision() == first || judgeClient(judge).Key != "other-key" {
		t.Fatal("key change not read live")
	}
	checkJudgeToggle(t, cfg, judge, name)
	checkJudgeFallback(t, cfg)
}

// 401 and a failing jev-latest are not retried; only an image request sends assets and the danger-zone header (§12.9).
func checkJudgeFallback(t *testing.T, cfg config.Config) {
	var models []string
	var assets bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model  string          `json:"model"`
			Assets json.RawMessage `json:"assets"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		models = append(models, body.Model)
		assets = len(body.Assets) > 0 && r.Header.Get("TypeSafe-Danger-Zone-Images") == "true"
		switch body.Model {
		case "jev-401":
			w.WriteHeader(401)
		case "jev-latest":
			_, _ = w.Write([]byte(`{"answers":{"q":{"noul":0.5}},"usage":{"input_tokens":7,"output_tokens":4}}`))
		default:
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	qs := []codex.JudgeQuestion{{ID: "q", Instructions: "?", True: "y", False: "n"}}
	images := map[string]codex.JudgeImage{"shot": {Format: "png", Data: []byte("png")}}
	for _, c := range []struct {
		model string
		want  []string
		ok    bool
	}{{"jev-preview", []string{"jev-preview", "jev-latest"}, true}, {"jev-401", []string{"jev-401"}, false}, {"jev-latest", []string{"jev-latest"}, true}} {
		for _, call := range []struct {
			state  any
			images map[string]codex.JudgeImage
		}{{"s", nil}, {map[string]string{"screen": "shot"}, images}} {
			models, assets = nil, false
			cfg.Judge = &config.Judge{Provider: "typesafe", Model: c.model}
			judge := liveJudge{dir: settingsDir(), settings: judgeSettings(cfg.Judge)}
			judge.http = judgeTestHTTP(srv.URL)
			writeTestFile(t, settingsFileIn("typesafe-auth.json"), `{"api_key":"test-key"}`)
			answers, usage, err := judge.NoulsImages(contractContext(t), call.state, call.images, qs)
			if (err == nil) != c.ok || strings.Join(models, ",") != strings.Join(c.want, ",") || assets != (call.images != nil) || (c.ok && (answers["q"] != 0.5 || usage.Input != 7 || usage.Output != 4)) {
				t.Fatalf("%s state=%v: models=%v assets=%v usage=%+v err=%v", c.model, call.state, models, assets, usage, err)
			}
		}
	}
}

func checkJudgeToggle(t *testing.T, cfg config.Config, judge liveJudge, name string) {
	toggle := filepath.Join(filepath.Dir(name), "judge.json")
	for _, c := range []struct {
		body string
		want bool
	}{{`{"enabled":false}`, false}, {`{}`, true}, {`not-json`, true}, {`{"enabled":true}`, true}} {
		body, want := c.body, c.want
		writeTestFile(t, toggle, body)
		if judge.Ready() != want || judgeEnabled(settingsDir()) != want {
			t.Fatalf("toggle %s: ready=%v", body, judge.Ready())
		}
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	cfg.Judge = &config.Judge{Provider: "typesafe", Model: "jev-test", URL: "http://127.0.0.1:8080/systemone"}
	local := liveJudge{dir: settingsDir(), settings: judgeSettings(cfg.Judge)}
	if !local.Ready() || judgeClient(local).Key != "" || judgeClient(local).Model != "jev-test" {
		t.Fatal("local server without key")
	}
}

type judgeTestTransport func(*http.Request) (*http.Response, error)

func (f judgeTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func judgeTestHTTP(endpoint string) *http.Client {
	return &http.Client{Transport: judgeTestTransport(func(r *http.Request) (*http.Response, error) {
		u, err := url.Parse(endpoint)
		if err != nil {
			return nil, err
		}
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host = u.Scheme, u.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
}

func caseChatJudge(t *testing.T) {
	testHome(t)
	var calls int
	refused := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if refused {
			w.WriteHeader(400)
			return
		}
		var body struct {
			Model, Instructions string
			Input               []codex.Item
			Text                struct {
				Format struct {
					Schema map[string]any
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Model != "cheap-model" || body.Instructions != judgeInstructions || len(body.Input) != 1 || body.Input[0].Role != "user" || len(body.Input[0].Images) != 0 {
			t.Error("invalid chat judge request", body)
		}
		schema := body.Text.Format.Schema
		want := map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "number"}, "other": map[string]any{"type": "number"}}, "required": []any{"q", "other"}, "additionalProperties": false}
		if !reflect.DeepEqual(schema, want) {
			t.Error("invalid score schema", schema)
		}
		if !strings.Contains(body.Input[0].Text, "judge-state") || !strings.Contains(body.Input[0].Text, "a question") {
			t.Error("missing judge input", body.Input)
		}
		fmt.Fprint(w, "event: response.output_item.done\ndata: {\"item\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"{\\\"q\\\":0.8,\\\"other\\\":0.2}\"}]}}\n\nevent: response.completed\ndata: {\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":17,\"output_tokens\":9}}}\n\n")
	}))
	defer srv.Close()
	p := newAccountProvider(t, "codex", srv.URL)
	switchClient(p, "codex", srv.URL, nil)
	j := liveJudge{dir: p.dir, settings: &config.Judge{Provider: "codex", Model: "cheap-model"}, provider: p}
	qs := []codex.JudgeQuestion{{ID: "q", Instructions: "a question"}, {ID: "other"}}
	answers, usage, err := j.Nouls(contractContext(t), "judge-state", qs)
	if err != nil || answers["q"] != .8 || usage != (codex.Usage{Input: 17, Output: 9}) || calls != 1 {
		t.Fatal(answers, usage, calls, err)
	}
	frozen, _ := j.Snapshot()
	writeProviderOrder(t, p, `{"codex":["codex-2","codex"]}`, p.now())
	refused = true
	_, usage, err = frozen.Nouls(contractContext(t), "judge-state", qs)
	var keyed interface{ KeyRevision() string }
	if err == nil || calls != 2 {
		t.Fatal("chat refusal retried or lost", calls, usage, err)
	}
	if !errors.As(err, &keyed) || keyed.KeyRevision() != "" {
		t.Fatal("non-401 response invented a credential identity", err)
	}
	checkChatJudgeOff(t, j, &calls)
}

func checkChatJudgeOff(t *testing.T, j liveJudge, calls *int) {
	for _, purpose := range []string{"assistant_review", "assistant_detect", "uicheck"} {
		if j.Supports(purpose) {
			t.Fatal("chat supports sensitive purpose", purpose)
		}
	}
	for _, key := range accountFiles(j.dir, "codex") {
		_, n, _ := accountNumberFromKey("codex", key)
		designOK(t, os.Remove(filepath.Join(j.dir, accountFileName("codex", n, ".json"))))
	}
	before := *calls
	if _, _, err := j.Nouls(context.Background(), "state", []codex.JudgeQuestion{{ID: "q"}}); !errors.Is(err, engine.ErrJudgeOff) || *calls != before {
		t.Fatal("missing account did not fail open", err, *calls)
	}
}

type judgeAuthWire struct {
	sent, final  chan string
	release      chan struct{}
	exchanges    chan struct{}
	tokenRefused bool
}

func (s *judgeAuthWire) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/token" {
		s.exchanges <- struct{}{}
		if s.tokenRefused {
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
		return
	}
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.sent <- key
	if key == "new-access" {
		s.final <- key
		select {
		case <-s.release:
		case <-r.Context().Done():
			return
		}
	}
	if key == "later-access" {
		fmt.Fprint(w, "event: response.output_item.done\ndata: {\"item\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"{\\\"q\\\":0.6}\"}]}}\n\nevent: response.completed\ndata: {\"response\":{\"status\":\"completed\"}}\n\n")
		return
	}
	w.WriteHeader(401)
	fmt.Fprint(w, `{"error":{"message":"model unauthorized"}}`)
}

func newJudgeAuth(t *testing.T, expired, tokenRefused bool) (liveJudge, *judgeAuthWire) {
	s := &judgeAuthWire{sent: make(chan string, 8), final: make(chan string, 1), release: make(chan struct{}), exchanges: make(chan struct{}, 4), tokenRefused: tokenRefused}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	p := newAccountProvider(t, "codex", server.URL)
	expires := p.now().Add(time.Hour)
	if expired {
		expires = p.now().Add(-time.Minute)
	}
	file := p.files["codex"]
	writeProviderLogin(t, file.path, "codex", "old", expires, p.now().Add(time.Second))
	_, err := p.loadClient("codex", file)
	designOK(t, err)
	switchClient(p, "codex", server.URL, nil)
	return liveJudge{dir: p.dir, settings: &config.Judge{Provider: "codex", Model: "cheap"}, provider: p}, s
}

type judgeAuthCase struct {
	name                        string
	expired, late, tokenRefused bool
}

func caseChatJudgeCredentials(t *testing.T) {
	for _, row := range []judgeAuthCase{
		{"expires", true, false, false}, {"first 401", false, false, false}, {"new login in flight", false, true, false}, {"token refused", true, false, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			j, wire := newJudgeAuth(t, row.expired, row.tokenRefused)
			frozen, _ := j.Snapshot()
			admitted := j.Revision()
			ctx, cancel := context.WithCancel(contractContext(t))
			result := make(chan error, 1)
			finished := make(chan struct{})
			go func() {
				defer close(finished)
				_, _, err := frozen.Nouls(ctx, "s", []codex.JudgeQuestion{{ID: "q"}})
				result <- err
			}()
			t.Cleanup(func() { cancel(); awaitSignal(t, finished) })
			release := sync.OnceFunc(func() { close(wire.release) })
			t.Cleanup(release)
			if !row.tokenRefused {
				select {
				case <-wire.final:
				case <-ctx.Done():
					t.Fatal("refreshed request did not arrive")
				}
				if row.late {
					file := j.provider.files["codex"]
					writeProviderLogin(t, file.path, "codex", "later", j.provider.now().Add(time.Hour), j.provider.now().Add(2*time.Second))
					designOK(t, file.auth.Reload())
				}
				release()
			}
			var err error
			select {
			case err = <-result:
			case <-ctx.Done():
				t.Fatal("judge did not finish")
			}
			checkJudgeAuthError(t, j, wire, err, admitted, row)
			if row.late {
				answers, _, err := j.Nouls(ctx, "s", []codex.JudgeQuestion{{ID: "q"}})
				if err != nil || answers["q"] != .6 {
					t.Fatal("new login unusable", answers, err)
				}
			}
		})
	}
}

func checkJudgeAuthError(t *testing.T, j liveJudge, wire *judgeAuthWire, err error, admitted string, row judgeAuthCase) {
	var rejected *codex.ErrProviderRejected
	var keyed interface{ KeyRevision() string }
	wantStatus := 401
	if row.tokenRefused {
		wantStatus = 400
	}
	if !errors.As(err, &rejected) || rejected.Status != wantStatus || !errors.As(err, &keyed) {
		t.Fatal("missing credential rejection identity", err)
	}
	if row.tokenRefused {
		if keyed.KeyRevision() != admitted || len(wire.sent) != 0 {
			t.Fatal("token endpoint lost the exchanged credential revision", err)
		}
		return
	}
	want := judgeIdentity(j.settings, keyRevision("\x00new-access\x00new-refresh"))
	if keyed.KeyRevision() != want || keyed.KeyRevision() == admitted || (keyed.KeyRevision() == j.Revision()) == row.late {
		t.Fatal("401 did not identify its actual sender", err)
	}
	if len(wire.sent) != 2-boolCount(row.expired) || len(wire.exchanges) != 1 {
		t.Fatal("unexpected refresh/model requests", len(wire.sent), len(wire.exchanges))
	}
}

func caseJudgeSourceCosts(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	ctx := context.Background()
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"prices","title":"prices","spec":"p","tasks":[{"id":"work","title":"work","spec":"work","touches":["a"]}]}`))
	designOK(t, err)
	designOK(t, s.AddGoal(ctx, goal, tasks, edges))
	_, err = s.StartRun(ctx, store.Run{GoalID: "prices", TaskID: "work", Attempt: 1, Round: 1, Stage: "implement", StartedAt: time.Now()})
	designOK(t, err)
	writeTestFile(t, settingsPath(), `{"judge":{"provider":"codex","model":"cheap"}}`)
	for _, model := range []string{"local:text", "codex:cheap"} {
		provider, name, _ := strings.Cut(model, ":")
		designOK(t, s.AddJudgeCall(ctx, store.JudgeCall{At: time.Now(), Purpose: "lessons", GoalID: "prices", TaskID: "work", Provider: provider, Model: name, Input: 1000000, Output: 9}))
	}
	settings := &config.Judge{Provider: "typesafe", Model: "text", URL: "http://localhost:9", MonthlyUSDCap: .001}
	view, err := judgeView(ctx, s, settings, project, time.Now())
	if err != nil || !reflect.DeepEqual(view["all"], consoleRow{"requests": int64(2), "input": int64(2000000), "output": int64(18), "cost": ""}) || view["cap"] != "" || view["name"] != "로컬 서버 text" {
		t.Fatal(view, err)
	}
	var out bytes.Buffer
	designOK(t, judgeUsageOutput(&out, view))
	if strings.Contains(out.String(), "$") {
		t.Fatal("non-TypeSafe rows priced", out.String())
	}
	out.Reset()
	designOK(t, usageOutput(ctx, s, nil, &out, project))
	if strings.Contains(out.String(), "$") {
		t.Fatal("non-TypeSafe aggregate priced", out.String())
	}
	designOK(t, s.AddJudgeCall(ctx, store.JudgeCall{At: time.Now(), Purpose: "lessons", GoalID: "prices", TaskID: "work", Provider: "typesafe", Model: "jev-old", Input: 1000000}))
	view, err = judgeView(ctx, s, settings, project, time.Now())
	if err != nil || view["all"].(consoleRow)["cost"] != "$0.0420" {
		t.Fatal("TypeSafe row not priced separately", view, err)
	}
	out.Reset()
	designOK(t, usageOutput(ctx, s, nil, &out, project))
	if !strings.Contains(out.String(), "$0.0420") {
		t.Fatal("mixed sources priced together", out.String())
	}
}

type judgeAvailabilityFixture struct {
	provider *fileProvider
	host     *engineHost
	port     *wakePort
	project  string
	store    *store.Store
	handler  http.Handler
	calls    atomic.Int32
	tokens   atomic.Int32
	refuse   atomic.Int32
	sent     chan string
}

func newJudgeAvailability(t *testing.T, second bool) *judgeAvailabilityFixture {
	return newJudgeAvailabilityFor(t, second, nil)
}

func newJudgeAvailabilityFor(t *testing.T, second bool, prepare func(*judgeAvailabilityFixture)) *judgeAvailabilityFixture {
	f := &judgeAvailabilityFixture{sent: make(chan string, 8)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/model" {
			if r.URL.Path == "/token" {
				f.tokens.Add(1)
			}
			w.WriteHeader(404)
			return
		}
		f.calls.Add(1)
		select {
		case f.sent <- r.Header.Get("Authorization"):
		default:
		}
		if status := f.refuse.Load(); status != 0 && r.Header.Get("Authorization") == "Bearer codex-access" {
			w.WriteHeader(int(status))
			if status == 429 {
				fmt.Fprint(w, `{"error":{"code":"insufficient_quota","message":"no credits"}}`)
			} else {
				fmt.Fprint(w, `{"error":{"message":"role denied"}}`)
			}
			return
		}
		fmt.Fprint(w, "event: response.output_item.done\ndata: {\"item\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"{\\\"q\\\":0.8}\"}]}}\n\nevent: response.completed\ndata: {\"response\":{\"status\":\"completed\"}}\n\n")
	}))
	t.Cleanup(server.Close)
	f.provider = newAccountProvider(t, "codex", server.URL)
	f.provider.now = time.Now
	if !second {
		designOK(t, os.Remove(f.provider.files["codex-2"].path))
		delete(f.provider.files, "codex-2")
	}
	for key, file := range f.provider.files {
		if file.auth != nil {
			switchClient(f.provider, key, server.URL, nil)
		}
	}
	f.host, _ = newHostFixture(t)
	f.host.provider = f.provider
	f.provider.useStore(contractContext(t), f.host.quota)
	f.project, f.store, _, f.handler = writeConsole(t)
	writeTestFile(t, settingsPath(), `{"judge":{"provider":"codex","model":"cheap-model"}}`)
	if prepare != nil {
		prepare(f)
	}
	designOK(t, f.host.loadSettings(contractContext(t)))
	var err error
	f.port, _, err = openExecutionPort(contractContext(t), "", []string{"127.0.0.1:0"})
	designOK(t, err)
	remove, err := publishExecutionEndpoint(f.port)
	designOK(t, err)
	ctx, cancel := context.WithCancel(contractContext(t))
	done := make(chan error, 1)
	go func() { done <- serveHost(ctx, f.host, f.port) }()
	t.Cleanup(func() {
		cancel()
		if err := awaitSignal(t, done); err != nil {
			t.Error(err)
		}
		designOK(t, remove())
	})
	f.calls.Store(0)
	return f
}

func (f *judgeAvailabilityFixture) live() liveJudge {
	return liveJudge{dir: f.provider.dir, settings: &config.Judge{Provider: "codex", Model: "cheap-model"}, provider: f.provider}
}

func caseJudgeAvailability(t *testing.T) {
	for _, row := range []struct {
		name   string
		second bool
		ready  bool
	}{
		{"ready", false, true}, {"rejected", false, false}, {"request", false, true}, {"exhausted", false, false},
		{"quota", false, false}, {"other model", false, true}, {"second account", true, true}, {"state write failure", false, false}, {"quota write failure", false, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newJudgeAvailability(t, row.second)
			f.block(t, row.name)
			checkJudgeAvailability(t, f, row.ready)
		})
	}
}

func (f *judgeAvailabilityFixture) block(t *testing.T, name string) {
	ctx := contractContext(t)
	switch name {
	case "rejected", "second account":
		f.refuse.Store(401)
		result, err := f.provider.Complete(ctx, codex.Request{Provider: "codex", Model: "cheap-model", CacheKey: "role"})
		f.refuse.Store(0)
		var rejected *codex.ErrProviderRejected
		wantAccount := map[string]string{"rejected": "", "second account": "codex-2"}[name]
		if !reflect.DeepEqual([]any{err == nil, errors.As(err, &rejected), result.Account}, []any{name == "second account", name == "rejected", wantAccount}) {
			t.Fatal("role request did not produce the expected account state", result, err)
		}
	case "request":
		f.refuse.Store(400)
		_, err := f.provider.Complete(ctx, codex.Request{Provider: "codex", Model: "cheap-model", CacheKey: "role"})
		f.refuse.Store(0)
		var rejected *codex.ErrRequestRejected
		if !errors.As(err, &rejected) || len(f.provider.state.Accounts) != 0 || len(readStateFile(t, f.provider.statePath).Accounts) != 0 {
			t.Fatal("request rejection disabled account", err, f.provider.state.Accounts)
		}
	case "exhausted":
		f.refuse.Store(429)
		_, err := f.provider.Complete(ctx, codex.Request{Provider: "codex", Model: "cheap-model", CacheKey: "role"})
		f.refuse.Store(0)
		var exhausted *codex.ErrAccountExhausted
		if !errors.As(err, &exhausted) {
			t.Fatal("role request did not exhaust account", err)
		}
	case "quota", "other model":
		label := "week · cheap"
		if name == "other model" {
			label = "week · different"
		}
		f.provider.saveQuota(ctx, "codex", codex.Quota{Windows: []codex.QuotaWindow{{Label: label, UsedPercent: 100, ResetsAt: time.Now().Add(time.Hour)}}})
	case "state write failure":
		designOK(t, os.MkdirAll(f.provider.statePath, 0700))
		f.provider.accountResult(ctx, "codex", "codex", "cheap-model", codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "denied", AuthRevision: f.provider.accountRevision("codex", "codex")})
	case "quota write failure":
		failed, err := store.Open(filepath.Join(t.TempDir(), "quota.sqlite3"))
		designOK(t, err)
		designOK(t, failed.Close())
		f.provider.store = failed
		f.provider.saveQuota(ctx, "codex", codex.Quota{Windows: []codex.QuotaWindow{{Label: "week · cheap", UsedPercent: 100, ResetsAt: time.Now().Add(time.Hour)}}})
		rows, err := homeQuotas(ctx)
		if err != nil || len(rows) != 0 {
			t.Fatal("fixture did not leave disk behind memory", rows, err)
		}
	}
}

func checkJudgeAvailability(t *testing.T, f *judgeAvailabilityFixture, ready bool) {
	f.provider.mu.Lock()
	before := mustJSON(t, f.provider.state)
	skips := mustJSON(t, f.provider.skipping)
	f.provider.mu.Unlock()
	auth := readFileString(t, filepath.Join(f.provider.dir, "codex-auth.json"))
	if _, err := os.Stat(f.provider.statePath); err == nil {
		old := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
		designOK(t, os.Chtimes(f.provider.statePath, old, old))
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	stateBytes, stateStamp, stateExists := judgeStateFile(t, f.provider.statePath)
	beforeCalls, beforeTokens := f.calls.Load(), f.tokens.Load()
	r := httptest.NewRecorder()
	f.handler.ServeHTTP(r, httptest.NewRequest("GET", "http://localhost:1234/api/settings", nil))
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	var response struct {
		Judge struct {
			Ready  bool     `json:"ready"`
			Unused []string `json:"unused"`
		} `json:"judge"`
	}
	designOK(t, json.Unmarshal(r.Body.Bytes(), &response))
	want := []string{"assistant_review", "assistant_detect", "uicheck"}
	if !ready {
		want = []string{"lessons", "relevant_files", "memory", "assistant_review", "assistant_detect", "uicheck"}
	}
	if response.Judge.Ready != ready || !reflect.DeepEqual(response.Judge.Unused, want) {
		t.Fatal("card does not match account selection", response.Judge)
	}
	checkJudgeUsageAvailability(t, f, ready)
	f.provider.mu.Lock()
	after, afterSkips := mustJSON(t, f.provider.state), mustJSON(t, f.provider.skipping)
	f.provider.mu.Unlock()
	afterBytes, afterStamp, afterExists := judgeStateFile(t, f.provider.statePath)
	if !bytes.Equal(before, after) || !bytes.Equal(skips, afterSkips) || auth != readFileString(t, filepath.Join(f.provider.dir, "codex-auth.json")) || f.calls.Load() != beforeCalls || f.tokens.Load() != beforeTokens || !bytes.Equal(stateBytes, afterBytes) || !stateStamp.Equal(afterStamp) || stateExists != afterExists {
		t.Fatal("availability read changed account state, credentials, skip records or sent a request")
	}
	checkJudgeAvailabilityCall(t, f, ready, beforeCalls)
}

func judgeStateFile(t *testing.T, path string) ([]byte, time.Time, bool) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, time.Time{}, false
	}
	designOK(t, err)
	if info.IsDir() {
		return nil, info.ModTime(), true
	}
	data, err := os.ReadFile(path)
	designOK(t, err)
	return data, info.ModTime(), true
}

func checkJudgeUsageAvailability(t *testing.T, f *judgeAvailabilityFixture, ready bool) {
	ctx := contractContext(t)
	view, err := judgeView(ctx, f.store, f.live().settings, f.project, time.Now())
	if err != nil || (view != nil) != ready {
		t.Fatal("empty usage view does not match account selection", view, err)
	}
	designOK(t, f.store.AddJudgeCall(ctx, store.JudgeCall{At: time.Now(), Purpose: "lessons", Provider: "codex", Model: "cheap-model"}))
	view, err = judgeView(ctx, f.store, f.live().settings, f.project, time.Now())
	if err != nil || view == nil || (view["status"] == "정상") != ready {
		t.Fatal("usage status does not match account selection", view, err)
	}
}

func checkJudgeAvailabilityCall(t *testing.T, f *judgeAvailabilityFixture, ready bool, beforeCalls int32) {
	answers, _, err := f.live().Nouls(contractContext(t), "s", []codex.JudgeQuestion{{ID: "q"}})
	if ready {
		if err != nil || answers["q"] != .8 {
			t.Fatal("available account did not judge", answers, err)
		}
	} else if !errors.Is(err, engine.ErrJudgeOff) || f.calls.Load() != beforeCalls {
		t.Fatal("unavailable account did not fail open", answers, err)
	}
}

func caseJudgeCredentialRead(t *testing.T) {
	f := newJudgeAvailability(t, false)
	file := f.provider.files["codex"]
	file.mu.Lock()
	before := file.auth.AccessToken
	file.mu.Unlock()
	writeProviderLogin(t, file.path, "codex", "new", time.Now().Add(time.Hour), time.Now().Add(time.Second))
	authFile := readFileString(t, file.path)
	tokens := f.tokens.Load()
	r := httptest.NewRecorder()
	f.handler.ServeHTTP(r, httptest.NewRequest("GET", "http://localhost:1234/api/settings", nil))
	if r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	file.mu.Lock()
	after := file.auth.AccessToken
	file.mu.Unlock()
	if before != after || authFile != readFileString(t, file.path) || f.tokens.Load() != tokens || f.calls.Load() != 0 {
		t.Fatal("availability query reloaded or refreshed credentials")
	}
	answers, _, err := f.live().Nouls(contractContext(t), "s", []codex.JudgeQuestion{{ID: "q"}})
	if err != nil || answers["q"] != .8 {
		t.Fatal("changed credentials could not be used by the real request", answers, err)
	}
	select {
	case sent := <-f.sent:
		if sent != "Bearer new-access" {
			t.Fatal("real request did not adopt changed credentials", sent)
		}
	case <-contractContext(t).Done():
		t.Fatal("real request did not arrive")
	}
}

func caseJudgeLiveSaveAvailability(t *testing.T) {
	f := newJudgeAvailability(t, false)
	settings, err := consoleSettings(f.project)
	designOK(t, err)
	revision := settings["revision"]
	for _, row := range []struct {
		provider, model string
		ready           bool
	}{
		{"coral", "deepseek", false}, {"codex", "cheap-model", true},
	} {
		body := consoleRow{"mode": "chat", "provider": row.provider, "model": row.model, "revision": revision}
		r := consolePost(f.handler, "/judge/settings", string(mustJSON(t, body)))
		if r.Code != 200 {
			t.Fatal("saved mode did not become observable", r.Code, r.Body)
		}
		var result struct {
			Revision string `json:"revision"`
			Judge    struct {
				Provider string   `json:"provider"`
				Ready    bool     `json:"ready"`
				Unused   []string `json:"unused"`
			} `json:"judge"`
		}
		designOK(t, json.Unmarshal(r.Body.Bytes(), &result))
		if result.Judge.Provider != row.provider || result.Judge.Ready != row.ready || len(result.Judge.Unused) != 6-3*boolCount(row.ready) {
			t.Fatal("save response used the previous judge", result.Judge)
		}
		revision = result.Revision
	}
}

func caseJudgeStoppedAvailability(t *testing.T) {
	for _, row := range []struct {
		name, state, reason, until string
		quota, ready               bool
	}{
		{"missing state", "", "", "", false, true},
		{"rejected", "rejected", "denied", "", false, true},
		{"credit hold", "exhausted", "credit: empty", "", false, false},
		{"empty credit detail", "exhausted", "credit:", "", false, false},
		{"credit with future until", "exhausted", "credit: empty", "future", false, false},
		{"credit with past until", "exhausted", "credit: empty", "past", false, false},
		{"model reset", "exhausted", "model_unsupported: missing", "future", false, false},
		{"expired model", "exhausted", "model_unsupported: missing", "past", false, true},
		{"stored quota", "active", "", "", true, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			testHome(t)
			project, _, _, handler := writeConsole(t)
			writeTestFile(t, settingsPath(), `{"judge":{"provider":"codex","model":"cheap-model"}}`)
			now := time.Now()
			writeProviderLogin(t, settingsFileIn("codex-auth.json"), "codex", "codex", now.Add(time.Hour), now)
			until := ""
			if row.until == "future" {
				until = now.Add(time.Hour).UTC().Format(time.RFC3339)
			} else if row.until == "past" {
				until = now.Add(-time.Hour).UTC().Format(time.RFC3339)
			}
			path := filepath.Join(filepath.Dir(settingsDir()), "data", "accounts.state")
			if row.state != "" {
				designOK(t, writeAccountState(path, accountsState{Accounts: map[string]accountState{"codex": {State: row.state, Reason: row.reason, Until: until}}, CacheKeys: map[string]accountCache{}}))
				old := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
				designOK(t, os.Chtimes(path, old, old))
			}
			before, stamp, exists := judgeStateFile(t, path)
			quota := homeQuotaStore(t)
			if row.quota {
				designOK(t, quota.SaveQuota(contractContext(t), "codex", store.Quota{Windows: []store.QuotaWindow{{Label: "week · cheap", UsedPercent: 100, ResetsAt: now.Add(time.Hour)}}}, now))
			}
			r := httptest.NewRecorder()
			handler.ServeHTTP(r, httptest.NewRequest("GET", "http://localhost:1234/api/settings", nil))
			if r.Code != 200 {
				t.Fatal(r.Code, r.Body)
			}
			var result struct {
				Judge struct {
					Ready  bool     `json:"ready"`
					Unused []string `json:"unused"`
				} `json:"judge"`
			}
			designOK(t, json.Unmarshal(r.Body.Bytes(), &result))
			after, afterStamp, afterExists := judgeStateFile(t, path)
			if result.Judge.Ready != row.ready || len(result.Judge.Unused) != 6-3*boolCount(row.ready) || !bytes.Equal(before, after) || !stamp.Equal(afterStamp) || exists != afterExists {
				t.Fatal("stopped read changed state or did not apply restart selection", result.Judge)
			}
			p := newFileProvider(project, quietLogger())
			p.useStore(contractContext(t), quota)
			judge := liveJudge{dir: settingsDir(), settings: &config.Judge{Provider: "codex", Model: "cheap-model"}, provider: p}
			if judge.Ready() != row.ready {
				t.Fatal("stopped view disagrees with actual initialization", judge.Ready())
			}
		})
	}
}

func caseJudgeAvailabilityFailure(t *testing.T) {
	t.Run("settings mismatch", func(t *testing.T) {
		f := newJudgeAvailability(t, false)
		f.host.settingsMu.Lock()
		f.host.judge = liveJudge{dir: f.provider.dir, settings: &config.Judge{Provider: "codex", Model: "different"}, provider: f.provider}
		f.host.settingsMu.Unlock()
		assertJudgeReadFailure(t, f)
	})
	t.Run("endpoint missing while child is alive", func(t *testing.T) {
		f := newJudgeAvailability(t, false)
		path := runtimePath(filepath.Dir(f.host.home), "execution.json")
		data := readFileString(t, path)
		designOK(t, os.Remove(path))
		t.Cleanup(func() { writeTestFile(t, path, data) })
		assertJudgeReadFailure(t, f)
	})
	t.Run("endpoint unavailable", func(t *testing.T) {
		f := newJudgeAvailability(t, false)
		designOK(t, f.port.listener.Close())
		select {
		case <-f.port.done:
		case <-contractContext(t).Done():
			t.Fatal("host port did not stop")
		}
		assertJudgeReadFailure(t, f)
	})
	for _, name := range []string{"invalid endpoint", "invalid account state"} {
		t.Run(name, func(t *testing.T) {
			testHome(t)
			_, _, _, handler := writeConsole(t)
			writeTestFile(t, settingsPath(), `{"judge":{"provider":"codex","model":"cheap-model"}}`)
			path := runtimePath(filepath.Dir(filepath.Dir(settingsDir())), "execution.json")
			if name == "invalid account state" {
				path = filepath.Join(filepath.Dir(settingsDir()), "data", "accounts.state")
			}
			writeTestFile(t, path, "not-json")
			r := httptest.NewRecorder()
			handler.ServeHTTP(r, httptest.NewRequest("GET", "http://localhost:1234/api/settings", nil))
			if r.Code != 500 || readFileString(t, path) != "not-json" {
				t.Fatal("invalid observation was treated as an account state", r.Code, r.Body)
			}
		})
	}
}

func assertJudgeReadFailure(t *testing.T, f *judgeAvailabilityFixture) {
	r := httptest.NewRecorder()
	f.handler.ServeHTTP(r, httptest.NewRequest("GET", "http://localhost:1234/api/settings", nil))
	if r.Code != 500 || !strings.Contains(r.Body.String(), "judge availability") {
		t.Fatal("failed observation was presented as a state", r.Code, r.Body)
	}
	view, err := judgeView(contractContext(t), f.store, f.live().settings, f.project, time.Now())
	if err == nil || view != nil {
		t.Fatal("usage hid failed observation", view, err)
	}
}

func caseGoogleJudge(t *testing.T) {
	testHome(t)
	settings := &config.Judge{Provider: "google", Model: "gemini-decision-1", MonthlyUSDCap: .00001}
	j := liveJudge{dir: settingsDir(), settings: settings}
	writeTestFile(t, settingsFileIn("typesafe-auth.json"), `{"api_key":"typesafe-only"}`)
	if j.Ready() {
		t.Fatal("TypeSafe key enabled Google")
	}
	if _, _, err := j.Nouls(t.Context(), "state", []codex.JudgeQuestion{{ID: "q"}}); !errors.Is(err, engine.ErrJudgeOff) {
		t.Fatal("keyless Google not off", err)
	}
	writeTestFile(t, settingsFileIn(googleAuthFile), `{"api_key":"google-secret"}`)
	if !j.Ready() || !judgeClient(j).Google || judgeClient(j).Key != "google-secret" {
		t.Fatal("Google not ready")
	}
	for _, purpose := range []string{"assistant_review", "assistant_detect", "uicheck"} {
		if j.Supports(purpose) {
			t.Fatal("Google supports sensitive purpose", purpose)
		}
	}
	frozen, _ := j.Snapshot()
	before := j.Revision()
	writeTestFile(t, settingsFileIn(googleAuthFile), `{"api_key":"new-google-secret"}`)
	if before == j.Revision() || frozen.(judgeSnapshot).client.Key != "google-secret" {
		t.Fatal("key snapshot not stable")
	}
	writeTestFile(t, settingsFileIn("judge.json"), `{"enabled":false}`)
	if j.Ready() {
		t.Fatal("disabled Google ready")
	}
	writeTestFile(t, settingsFileIn("judge.json"), `{"enabled":true}`)
	checkGoogleJudgeUsage(t, j)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(429)
		fmt.Fprint(w, "new-google-secret")
	}))
	defer server.Close()
	j.http = judgeTestHTTP(server.URL)
	_, _, err := j.Nouls(t.Context(), "state", []codex.JudgeQuestion{{ID: "q"}})
	if err == nil || strings.Contains(err.Error(), "new-google-secret") || calls.Load() != 1 {
		t.Fatal("Google refusal leaked key or tried Jev fallback", calls.Load(), err)
	}
}

func checkGoogleJudgeUsage(t *testing.T, j liveJudge) {
	ctx := contractContext(t)
	project, s := projectStore(t)
	clock := &usageWireClock{at: time.Now(), waits: make(chan time.Duration), advance: make(chan struct{})}
	clock.end, _ = contractDeadline(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/model" {
			fmt.Fprint(w, usageWireFrame("codex", `{"input_tokens":1,"output_tokens":1}`, "reply", `{"text":"answer"}`, ""))
			return
		}
		calls.Add(1)
		if r.URL.Path != "/v1beta/decisions" || r.Header.Get("x-goog-api-key") != "new-google-secret" {
			t.Error("wrong live Google request")
		}
		fmt.Fprint(w, `{"answers":{"q0":{"noul":0.9}},"usage":{"total_input_tokens":17}}`)
	}))
	defer server.Close()
	j.http = judgeTestHTTP(server.URL)
	roles := filepath.Join(project, ".theora", "roles")
	writeTestFile(t, filepath.Join(roles, "designer", "agent.md"), strings.Repeat("Read memory then reply. ", 200))
	writeTestFile(t, filepath.Join(roles, "designer", "tools.md"), "Use reply to finish.")
	memory := filepath.Join(project, ".theora", "assistant", "memory")
	writeTestFile(t, filepath.Join(memory, "MEMORY.md"), "- [Topic](topic.md) — description\n")
	writeTestFile(t, filepath.Join(memory, "topic.md"), "topic body")
	wake := make(chan struct{}, 32)
	cfg := config.Default(project, roles)
	role := engine.Role{Provider: "codex", Model: "test", ContextTokens: 200000}
	e := engine.New(engine.Deps{Store: s, ProjectPath: project, Branch: "main", RoleContractsDir: roles,
		Git: chatWriteGit{dir: project}, Provider: usageWireProvider(t, "codex", server.URL, clock), Judge: j,
		Clock: clock, Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role},
		Revision: func() string { return "" }, Logger: quietLogger(), AfterWake: func() { wake <- struct{}{} },
	})
	defer e.Leave(ctx)
	chat, _, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "Read topic then answer", Model: `{"provider":"codex","model":"test","context_tokens":200000}`, ScopeMode: "sandbox"}, clock.Now())
	designOK(t, err)
	designOK(t, e.Tick(ctx))
	for {
		select {
		case <-wake:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		_, turns, err := s.DesignChat(ctx, chat)
		designOK(t, err)
		if len(turns) == 1 && turns[0].Complete() {
			if turns[0].Answer != "answer" {
				events, _ := s.Events(ctx, turns[0].RunID)
				t.Fatal("chat failed", turns[0], events)
			}
			break
		}
	}
	designOK(t, e.Leave(ctx))
	if calls.Load() != 1 {
		t.Fatal("Google request count", calls.Load())
	}
	db := compareDB(t, project)
	var provider, model string
	var input, output int
	var cost any
	designOK(t, db.QueryRowContext(ctx, "SELECT provider,model,input,output,estimated_usd FROM usage WHERE kind='judge'").Scan(&provider, &model, &input, &output, &cost))
	if provider != "google" || model != "gemini-decision-1" || input != 17 || output != 0 || cost != nil {
		t.Fatal("Google usage mismatch", provider, model, input, output, cost)
	}
}

func judgeClient(j liveJudge) codex.Judge {
	c, _, _, _ := j.client()
	return c
}
