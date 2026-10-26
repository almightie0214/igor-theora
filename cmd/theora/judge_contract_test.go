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
			answers, usage, err := judge.NoulsImages(context.Background(), call.state, call.images, qs)
			if (err == nil) != c.ok || strings.Join(models, ",") != strings.Join(c.want, ",") || usage.Requests != len(c.want) || assets != (call.images != nil) || (c.ok && (answers["q"] != 0.5 || usage.InputTokens != 7 || usage.OutputTokens != 4)) {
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
	answers, usage, err := j.Nouls(context.Background(), "judge-state", qs)
	if err != nil || answers["q"] != .8 || usage != (codex.JudgeUsage{Requests: 1, InputTokens: 17, OutputTokens: 9}) || calls != 1 {
		t.Fatal(answers, usage, calls, err)
	}
	frozen, _ := j.Snapshot()
	writeProviderOrder(t, p, `{"codex":["codex-2","codex"]}`, p.now())
	refused = true
	_, usage, err = frozen.Nouls(context.Background(), "judge-state", qs)
	var keyed interface{ KeyRevision() string }
	if err == nil || usage.Requests != 1 || calls != 2 {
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
			w.WriteHeader(401)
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
			t.Cleanup(func() { cancel(); <-finished })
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
				close(wire.release)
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
	if !errors.As(err, &rejected) || rejected.Status != 401 || !errors.As(err, &keyed) {
		t.Fatal("missing 401 identity", err)
	}
	if row.tokenRefused {
		if keyed.KeyRevision() != "" || len(wire.sent) != 0 {
			t.Fatal("token endpoint invented model credentials", err)
		}
		return
	}
	want := judgeIdentity(j.settings, keyRevision("\x00new-access"))
	if keyed.KeyRevision() != want || keyed.KeyRevision() == admitted || (keyed.KeyRevision() == j.Revision()) == row.late {
		t.Fatal("401 did not identify its actual sender", err)
	}
	if len(wire.sent) != 2-boolCount(row.expired) || len(wire.exchanges) != 1 {
		t.Fatal("unexpected refresh/model requests", len(wire.sent), len(wire.exchanges))
	}
}

func caseLocalJudgeKey(t *testing.T) {
	testHome(t)
	writeTestFile(t, settingsFileIn("typesafe-auth.json"), `{"api_key":"never-send-this-key"}`)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "" {
			t.Error("TypeSafe key sent to local server")
		}
		fmt.Fprint(w, `{"answers":{"q":{"noul":0.3}},"usage":{"input_tokens":5}}`)
	}))
	defer srv.Close()
	j := liveJudge{dir: settingsDir(), settings: &config.Judge{Provider: "typesafe", Model: "local-text", URL: srv.URL}}
	answers, _, err := j.Nouls(context.Background(), "s", []codex.JudgeQuestion{{ID: "q"}})
	if err != nil || calls != 1 || answers["q"] != .3 {
		t.Fatal(answers, calls, err)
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
		designOK(t, s.AddJudgeUsage(ctx, store.JudgeUsage{At: time.Now(), Purpose: "lessons", GoalID: "prices", TaskID: "work", Model: model, Requests: 1, InputTokens: 1000000, OutputTokens: 9}))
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
	console, err := consoleUsage(ctx, s, project, "goal")
	if err != nil || strings.Contains(out.String(), "$") || console["total"].(consoleRow)["jev"] != "" {
		t.Fatal("non-TypeSafe aggregate priced", console, out.String(), err)
	}
	designOK(t, s.AddJudgeUsage(ctx, store.JudgeUsage{At: time.Now(), Purpose: "lessons", GoalID: "prices", TaskID: "work", Model: "jev-old", Requests: 1, InputTokens: 1000000}))
	view, err = judgeView(ctx, s, settings, project, time.Now())
	if err != nil || view["all"].(consoleRow)["cost"] != "$0.0420" {
		t.Fatal("old TypeSafe row not priced separately", view, err)
	}
	out.Reset()
	designOK(t, usageOutput(ctx, s, nil, &out, project))
	console, err = consoleUsage(ctx, s, project, "goal")
	if err != nil || !strings.Contains(out.String(), "$0.0420") || console["total"].(consoleRow)["jev"] != "$0.0420" {
		t.Fatal("mixed sources priced together", console, out.String(), err)
	}
}

func judgeClient(j liveJudge) codex.Judge {
	c, _, _, _ := j.client()
	return c
}
