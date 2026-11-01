package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

func caseConsoleJudgeKey(t *testing.T) {
	t.Run("modes", caseConsoleJudgeModes)
	t.Run("key_case", caseJudgeSettingsCase)
	t.Run("monthly cap", caseJudgeCap)
	t.Run("PC month", caseJudgePCMonth)
	t.Run("posted revisions", caseConsolePostedRevisions)
	testHome(t)
	_, _, c, h := writeConsole(t)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch {
		case r.URL.Path == "/login":
		case r.Header.Get("Authorization") == "Bearer moved-key":
			http.Redirect(w, r, "/login", http.StatusFound)
		case r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer good-key":
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer server.Close()
	c.judgeModels = server.URL + "/v1/models"
	path := settingsFileIn("typesafe-auth.json")
	if key, enabled := settingsJudge(t, h); key || !enabled {
		t.Fatal("judge before save", key, enabled)
	}
	checkJudgeKeyRejected(t, h, &hits, path)
	if r := consolePost(h, "/judge/key", `{"key":"good-key"}`); r.Code != 200 || strings.Contains(r.Body.String(), "good-key") {
		t.Fatal(r.Code, r.Body)
	}
	info, err := os.Stat(path)

	if err != nil || (info.Mode().Perm() != 0600 && info.Mode().Perm() != 0666) || readJudgeKey(settingsDir()) != "good-key" {
		t.Fatal(info, err, readJudgeKey(settingsDir()))
	}
	if key, enabled := settingsJudge(t, h); !key || !enabled {
		t.Fatal("judge after save", key, enabled)
	}
	server.Close()
	if r := consolePost(h, "/judge/key", `{"key":"good-key"}`); r.Code != 502 || strings.Contains(r.Body.String(), "good-key") {
		t.Fatal(r.Code, r.Body)
	}
	checkJudgeToggleDelete(t, h, path)
}

func checkJudgeKeyRejected(t *testing.T, h http.Handler, hits *atomic.Int32, path string) {
	for _, body := range []string{`{"key":""}`, `{"key":"a b"}`, `{"key":"키"}`, `{"key":"good-key","extra":1}`, `{"key":"` + strings.Repeat("k", 1025) + `"}`} {
		if r := consolePost(h, "/judge/key", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("invalid input reached TypeSafe", hits.Load())
	}
	for key, status := range map[string]string{"bad-key": "HTTP 401", "moved-key": "HTTP 302"} {
		r := consolePost(h, "/judge/key", `{"key":"`+key+`"}`)
		if r.Code != 400 || !strings.Contains(r.Body.String(), status) || strings.Contains(r.Body.String(), key) {
			t.Fatal(key, r.Code, r.Body)
		}
	}
	if hits.Load() != 2 {
		t.Fatal("a redirect was followed", hits.Load())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("rejected key was saved", err)
	}
}

func checkJudgeToggleDelete(t *testing.T, h http.Handler, path string) {
	for _, req := range [][2]string{{"/judge/enabled", `{}`}, {"/judge/enabled", `{"enabled":"no"}`}, {"/judge/enabled", `{"enabled":null}`}, {"/judge/delete", `{"enabled":true}`}, {"/judge/delete", `{"enabled":null}`}} {
		if r := consolePost(h, req[0], req[1]); r.Code != 400 {
			t.Fatal(req, r.Code, r.Body)
		}
	}
	if readJudgeKey(filepath.Dir(path)) == "" {
		t.Fatal("a rejected delete removed the key")
	}
	for _, enabled := range []bool{false, true} {
		body, _ := json.Marshal(map[string]bool{"enabled": enabled})
		if r := consolePost(h, "/judge/enabled", string(body)); r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
		if _, on := settingsJudge(t, h); on != enabled {
			t.Fatal("toggle", enabled, on)
		}
	}
	for range 2 {
		if r := consolePost(h, "/judge/delete", `{}`); r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("key not deleted", err)
	}
	if key, _ := settingsJudge(t, h); key {
		t.Fatal("settings still report a key")
	}
}

func caseConsoleJudgeModes(t *testing.T) {
	testHome(t)
	project, _, c, h := writeConsole(t)
	c.wakeEngine = func(string, string) {}
	writeTestFile(t, settingsPath(), `{"judge":{"provider":"typesafe","model":"custom","url":"http://localhost:9","usd_per_million_input":0.7,"monthly_usd_cap":3}}`)
	writeTestFile(t, settingsFileIn("typesafe-auth.json"), `{"api_key":"good-key"}`)
	for _, row := range []struct {
		mode, provider, model, url string
		unused                     int
	}{
		{"local", "typesafe", "laya", "http://127.0.0.1:8000/v1/systemone", 3},
		{"chat", "codex", "cheap", "", 6},
		{"jev", "typesafe", "jev-preview", "", 0},
	} {
		t.Run(row.mode, func(t *testing.T) {
			settings, err := consoleSettings(project)
			designOK(t, err)
			body := consoleRow{"mode": row.mode, "revision": settings["revision"]}
			if row.mode != "jev" {
				body["provider"], body["model"], body["url"] = row.provider, row.model, row.url
			}
			r := consolePost(h, "/judge/settings", string(mustJSON(t, body)))
			if r.Code != 200 || strings.Contains(r.Body.String(), "good-key") {
				t.Fatal(r.Code, r.Body)
			}
			cfg, err := config.Load(projectConfigPath(project))
			designOK(t, err)
			j := cfg.Judge
			if j.Provider != row.provider || j.Model != row.model || j.URL != row.url || *j.USDPerMillionInput != .7 || j.MonthlyUSDCap != 3 {
				t.Fatal("judge partial save", j)
			}
			settings, err = consoleSettings(project)
			designOK(t, err)
			card := settings["judge"].(consoleRow)
			if card["mode"] != row.mode || card["ready"] != (row.unused < 6) || len(card["unused"].([]string)) != row.unused {
				t.Fatal("judge card state", card)
			}
			checkJudgeModeToggle(t, h, project, row.unused)
			if r = consolePost(h, "/judge/settings", string(mustJSON(t, body))); r.Code != 409 {
				t.Fatal("stale revision", r.Code, r.Body)
			}
		})
	}
	checkJudgeSettingsRejected(t, h, project)
	writeTestFile(t, settingsPath(), `{"judge":{"provider":"coral","model":"deepseek"}}`)
	writeTestFile(t, settingsFileIn("coral-auth.json"), `{"provider":"coral","api_key":"good-key"}`)
	card, err := consoleSettings(project)
	designOK(t, err)
	want := []string{"assistant_review", "assistant_detect", "uicheck"}
	if j := card["judge"].(consoleRow); j["ready"] != true || !reflect.DeepEqual(j["unused"], want) {
		t.Fatal("connected chat state", j)
	}
}

func caseJudgeCap(t *testing.T) {
	testHome(t)
	project, _, c, h := writeConsole(t)
	wakes := 0
	c.wakeEngine = func(string, string) { wakes++ }
	original := `{"judge":{"provider":"typesafe","model":"custom","url":"http://localhost:9","usd_per_million_input":0.7,"monthly_usd_cap":3},"limits":{"max_fix_rounds":7}}`
	writeTestFile(t, settingsPath(), original)
	settings, err := consoleSettings(project)
	designOK(t, err)
	for _, value := range []string{"null", "-1", `"5"`, "1e309", "true"} {
		body := `{"monthly_usd_cap":` + value + `,"revision":"` + settings["revision"].(string) + `"}`
		if r := consolePost(h, "/judge/cap", body); r.Code != 400 || readFileString(t, settingsPath()) != original {
			t.Fatal("invalid cap changed file", value, r.Code, r.Body)
		}
	}
	if r := consolePost(h, "/judge/cap", string(mustJSON(t, consoleRow{"revision": settings["revision"]}))); r.Code != 200 || readFileString(t, settingsPath()) != original {
		t.Fatal("omitted cap changed file", r.Code, r.Body)
	}
	if wakes != 0 {
		t.Fatal("invalid or omitted cap woke the engine", wakes)
	}
	stale := settings["revision"]
	want, err := config.Parse(settingsPath(), []byte(original))
	designOK(t, err)
	for _, capUSD := range []float64{0, .25} {
		r := consolePost(h, "/judge/cap", string(mustJSON(t, consoleRow{"monthly_usd_cap": capUSD, "revision": settings["revision"]})))
		if r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
		settings, err = consoleSettings(project)
		designOK(t, err)
		j := settings["judge"].(consoleRow)
		cfg, err := config.Load(projectConfigPath(project))
		want.Judge.MonthlyUSDCap = capUSD
		if err != nil || !reflect.DeepEqual([]any{j["monthly_usd_cap"], cfg.Judge, cfg.Limits.MaxFixRounds}, []any{capUSD, want.Judge, 7}) {
			t.Fatal("cap save changed other settings or did not reload", settings, cfg, err)
		}
	}
	before := readFileString(t, settingsPath())
	for _, body := range []consoleRow{{"monthly_usd_cap": 9, "revision": stale}, {"revision": stale}} {
		if r := consolePost(h, "/judge/cap", string(mustJSON(t, body))); r.Code != 409 || readFileString(t, settingsPath()) != before {
			t.Fatal("stale cap changed file", r.Code, r.Body)
		}
	}
	if wakes != 2 {
		t.Fatal("cap saves or stale requests changed wake count", wakes)
	}
}

func caseJudgePCMonth(t *testing.T) {
	f := newJevFixture(t)
	f.usage(t, f.projects[0], 1000000)
	f.usage(t, f.projects[1], 5000000)
	view, err := judgeView(contractContext(t), f.projects[0], f.judge.settings, f.paths[0], f.at)
	designOK(t, err)
	if view["month"].(consoleRow)["cost"] != "$1.0000" || view["pc_month_cost"] != "$6.0000" || view["percent"] != float64(120) || view["cap"] != "$5" || view["status"] != "한도 도달" {
		t.Fatal("project audit and PC month were conflated", view)
	}
	for _, row := range []struct {
		capUSD  float64
		percent any
	}{{1e-20, float64(6e22)}, {1e-320, nil}} {
		settings := *f.judge.settings
		settings.MonthlyUSDCap = row.capUSD
		view, err := judgeView(contractContext(t), f.projects[0], &settings, f.paths[0], f.at)
		if err != nil || view["percent"] != row.percent {
			t.Fatal("small finite cap produced an invalid percentage", view, err)
		}
	}
	writeTestFile(t, filepath.Join(f.home, "projects.json"), "broken")
	view, err = judgeView(contractContext(t), f.projects[0], f.judge.settings, f.paths[0], f.at)
	designOK(t, err)
	if view["pc_month_cost"] != nil || view["percent"] != nil || view["cap"] != "$5" || view["month"].(consoleRow)["cost"] != "$1.0000" {
		t.Fatal("incomplete PC month became zero or lost project audit", view)
	}
}

func caseJudgeSettingsCase(t *testing.T) {
	testHome(t)
	project, _, c, h := writeConsole(t)
	c.wakeEngine = func(string, string) {}
	original := `{"judge":{"provider":"typesafe","model":"laya","URL":"http://localhost:8","usd_per_million_input":0.7,"monthly_usd_cap":3}}`
	for _, row := range []struct{ mode, provider, model string }{
		{"jev", "typesafe", "jev-preview"}, {"chat", "codex", "luna"},
	} {
		t.Run(row.mode, func(t *testing.T) {
			writeTestFile(t, settingsPath(), original)
			settings, err := consoleSettings(project)
			designOK(t, err)
			body := consoleRow{"mode": row.mode, "provider": row.provider, "model": row.model, "revision": settings["revision"]}
			r := consolePost(h, "/judge/settings", string(mustJSON(t, body)))
			if r.Code != 200 {
				t.Fatal(r.Code, r.Body)
			}
			var result struct {
				Judge struct {
					Mode, Provider, Model, URL string
				} `json:"judge"`
			}
			if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Judge.Mode != row.mode || result.Judge.Provider != row.provider || result.Judge.Model != row.model || result.Judge.URL != "" {
				t.Fatal("response kept the old server", result.Judge)
			}
			cfg, err := config.Load(projectConfigPath(project))
			designOK(t, err)
			if cfg.Judge.URL != "" || *cfg.Judge.USDPerMillionInput != .7 || cfg.Judge.MonthlyUSDCap != 3 {
				t.Fatal("stored judge or prices changed", cfg.Judge)
			}
		})
	}
}

func checkJudgeModeToggle(t *testing.T, h http.Handler, project string, unused int) {
	before, err := os.ReadFile(settingsPath())
	designOK(t, err)
	for _, enabled := range []bool{false, true} {
		r := consolePost(h, "/judge/enabled", string(mustJSON(t, consoleRow{"enabled": enabled})))
		if r.Code != 200 {
			t.Fatal(r.Code, r.Body)
		}
		after, err := os.ReadFile(settingsPath())
		designOK(t, err)
		if !bytes.Equal(before, after) {
			t.Fatal("toggle changed saved mode")
		}
		displayed, err := consoleSettings(project)
		designOK(t, err)
		count := unused
		if !enabled {
			count = 6
		}
		if len(displayed["judge"].(consoleRow)["unused"].([]string)) != count {
			t.Fatal("toggle unused list", displayed["judge"])
		}
	}
}

func checkJudgeSettingsRejected(t *testing.T, h http.Handler, project string) {
	before, err := os.ReadFile(settingsPath())
	designOK(t, err)
	settings, err := consoleSettings(project)
	designOK(t, err)
	for _, body := range []consoleRow{
		{"mode": "other"}, {"mode": "local", "url": "file:///tmp/x", "model": "laya"},
		{"mode": "local", "url": "http://user:secret@localhost:8", "model": "laya"},
		{"mode": "local", "url": "", "model": "laya"},
		{"mode": "local", "url": "http://localhost:8", "model": ""},
		{"mode": "chat", "provider": "unknown", "model": "cheap"},
		{"mode": "chat", "provider": "codex", "model": " "},
		{"mode": "chat", "provider": "typesafe", "model": "cheap"},
	} {
		body["revision"] = settings["revision"]
		r := consolePost(h, "/judge/settings", string(mustJSON(t, body)))
		if r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
		after, err := os.ReadFile(settingsPath())
		designOK(t, err)
		if !bytes.Equal(before, after) {
			t.Fatal("invalid settings changed file", body)
		}
	}
}

type judgeScreenProbe struct {
	source    *screenSource
	control   *consoleControl
	handler   http.Handler
	events    <-chan screenWire
	marks     chan struct{}
	readMarks chan struct{}
	peerMarks chan struct{}
	readMark  string
	reads     chan []string
	changes   chan []string
	count     atomic.Int32
	root      string
}

func newJudgeScreen(t *testing.T) (*judgeAvailabilityFixture, *judgeScreenProbe) {
	return newJudgeScreenFor(t, false, true, nil)
}

func newJudgeScreenFor(t *testing.T, second, wantReady bool, prepare func(*judgeAvailabilityFixture)) (*judgeAvailabilityFixture, *judgeScreenProbe) {
	ticks := make(chan string, 8)
	f := newJudgeAvailabilityFor(t, second, func(f *judgeAvailabilityFixture) {
		hostRegistry(t, projectEntry{Name: "screen", Path: f.project})
		// The real host reloads settings; role-catalog I/O is outside this screen contract.
		f.host.reader = newSettingsReader(f.host.logger, func(context.Context, string) (*codex.Client, error) {
			return nil, errors.New("catalog unavailable in screen fixture")
		})
		build := f.host.build
		f.host.build = func(ctx context.Context, cfg config.Config, log *slog.Logger) (engine.Deps, func() error, error) {
			deps, close, err := build(ctx, cfg, log)
			if err != nil {
				return deps, close, err
			}
			after := deps.AfterTick
			deps.AfterTick = func() {
				if after != nil {
					after()
				}
				select {
				case ticks <- cfg.Project.Path:
				default:
				}
			}
			return deps, close, nil
		}
		if prepare != nil {
			prepare(f)
		}
	})
	waitJudgeScreenTicks(t, f.project, ticks)
	ready, err := judgeActive(contractContext(t), settingsDir(), f.live().settings)
	if err != nil || ready != wantReady {
		t.Fatal("host is not ready", ready, err)
	}
	p := &judgeScreenProbe{marks: make(chan struct{}, 1), readMarks: make(chan struct{}, 1), peerMarks: make(chan struct{}, 1), readMark: "judge-read-mark", reads: make(chan []string, 32), changes: make(chan []string, 32)}
	p.root, err = engineRoot()
	designOK(t, err)
	signals := screenSignals(contractContext(t), f.project)
	p.control = newConsoleControl(contractContext(t), f.project, "", signals)
	p.handler = uiHandlerControl(f.store, f.project, "127.0.0.1:1234", "", signals, p.control)
	stop, err := openChangeHub(func(project string, tables []string) {
		if slices.Contains(tables, "judge-test-mark") {
			p.marks <- struct{}{}
			return
		}
		if slices.Contains(tables, "judge-read-mark") {
			p.readMarks <- struct{}{}
			return
		}
		if slices.Contains(tables, "judge-peer-mark") {
			p.peerMarks <- struct{}{}
			return
		}
		signals.hub.incoming(project, tables)
		select {
		case p.changes <- tables:
		case <-signals.ctx.Done():
		}
	}, nil)
	designOK(t, err)
	t.Cleanup(stop)
	registry := consoleProjectSources(f.project)
	source, err := registry.resolve("")
	designOK(t, err)
	p.source, err = signals.screenSource(contractContext(t), registry, source)
	designOK(t, err)
	t.Cleanup(func() { signals.screenRemove([]*screenSource{p.source}, nil) })
	p.watchReads()
	p.events = openScreen(t, signals, f.project, "")
	return f, p
}

func waitJudgeScreenTicks(t *testing.T, project string, ticks <-chan string) {
	pending := consoleProjectSources(project).Sources
	for len(pending) != 0 {
		select {
		case path := <-ticks:
			pending = slices.DeleteFunc(pending, func(source consoleProjectSource) bool { return sameProjectPath(source.Path, path) })
		case <-contractContext(t).Done():
			t.Fatal("project engine did not reach its first tick", pending)
		}
	}
}

func newJudgeScreenPeer(t *testing.T, f *judgeAvailabilityFixture, first *judgeScreenProbe, project string) *judgeScreenProbe {
	signals := first.control.signals
	registry := consoleProjectSources(f.project)
	var source consoleProjectSource
	for _, candidate := range registry.Sources {
		if sameProjectPath(candidate.Path, project) {
			source = candidate
		}
	}
	if source.ID == "" {
		t.Fatal("missing second project", project)
	}
	p := &judgeScreenProbe{control: first.control, handler: first.handler, marks: first.marks, readMarks: first.peerMarks, readMark: "judge-peer-mark", reads: make(chan []string, 32), changes: make(chan []string, 32), root: first.root}
	var err error
	p.source, err = signals.screenSource(contractContext(t), registry, source)
	designOK(t, err)
	t.Cleanup(func() { signals.screenRemove([]*screenSource{p.source}, nil) })
	p.watchReads()
	p.events = openScreen(t, signals, f.project, "?project="+url.QueryEscape(source.ID))
	return p
}

func (p *judgeScreenProbe) watchReads() {
	p.source.read <- struct{}{}
	defer func() { <-p.source.read }()
	load := p.source.load
	p.source.load = func(ctx context.Context, last screenView, tables []string) (screenView, error) {
		view, err := load(ctx, last, tables)
		if err != nil {
			return view, err
		}
		p.count.Add(1)
		sendChange(p.root, []string{p.readMark})
		select {
		case <-p.readMarks:
		case <-ctx.Done():
			return view, ctx.Err()
		}
		p.source.mu.Lock()
		pending := append([]string(nil), p.source.pending...)
		p.source.mu.Unlock()
		select {
		case p.reads <- pending:
		case <-ctx.Done():
			return view, ctx.Err()
		}
		return view, nil
	}
}

func (p *judgeScreenProbe) readDone(t *testing.T) {
	select {
	case pending := <-p.reads:
		if len(pending) != 0 {
			t.Fatal("read caused another screen change", pending)
		}
	case <-contractContext(t).Done():
		t.Fatal("screen did not finish reading")
	}
}

func (p *judgeScreenProbe) idle(t *testing.T, before int32) {
	sendChange(p.root, []string{"judge-test-mark"})
	awaitSignal(t, p.marks)
	p.source.mu.Lock()
	pending := append([]string(nil), p.source.pending...)
	p.source.mu.Unlock()
	if len(pending) != 0 || p.count.Load() != before {
		t.Fatal("idle observation repeated a screen read", pending, before, p.count.Load())
	}
	select {
	case tables := <-p.changes:
		t.Fatal("idle observation emitted another change", tables)
	default:
	}
	select {
	case event, ok := <-p.events:
		t.Fatal("idle stream emitted another event", event, ok)
	default:
	}
}

func (p *judgeScreenProbe) changed(t *testing.T) {
	sendChange(p.root, []string{"judge-test-mark"})
	awaitSignal(t, p.marks)
	select {
	case tables := <-p.changes:
		if !slices.Contains(tables, "login") {
			t.Fatal("account change used the wrong signal", tables)
		}
	default:
		t.Fatal("account change was not published")
	}
}

func (p *judgeScreenProbe) directChange(t *testing.T, before int32) {
	p.source.mu.Lock()
	busy := p.source.busy || len(p.source.pending) != 0
	p.source.mu.Unlock()
	if !busy && p.count.Load() == before {
		t.Fatal("configuration change did not schedule a screen read")
	}
}

func (p *judgeScreenProbe) noDirectChange(t *testing.T, before int32) {
	p.source.read <- struct{}{}
	p.source.mu.Lock()
	pending := len(p.source.pending)
	busy := p.source.busy
	p.source.mu.Unlock()
	<-p.source.read
	if pending != 0 || busy || p.count.Load() != before {
		t.Fatal("unchanged or failed configuration emitted a screen change", pending, busy, before, p.count.Load())
	}
	p.idle(t, before)
}

func caseJudgeScreenAvailability(t *testing.T) {
	for _, name := range []string{"rejected", "quota", "exhausted", "state write failure", "quota write failure"} {
		t.Run(name, func(t *testing.T) {
			f, p := newJudgeScreen(t)
			checkJudgeScreenBase(t, p, true)
			blockJudgeScreen(t, f, name)
			p.changed(t)
			checkJudgeScreenChange(t, f, p, false)
			if name == "quota" {
				f.provider.mu.Lock()
				q := f.provider.quotas["codex"]
				f.provider.mu.Unlock()
				before := p.count.Load()
				f.provider.saveQuota(contractContext(t), "codex", q)
				p.idle(t, before)
			}
			if name == "quota" || name == "exhausted" {
				unblockJudgeScreen(t, f, name)
				p.changed(t)
				checkJudgeScreenChange(t, f, p, true)
				if name == "exhausted" {
					before := p.count.Load()
					unblockJudgeScreen(t, f, name)
					p.idle(t, before)
				}
			}
		})
	}
}

func checkJudgeScreenBase(t *testing.T, p *judgeScreenProbe, ready bool) {
	base := nextScreen(t, p.events)
	if base.event != "base" {
		t.Fatal("missing screen base", base)
	}
	snapshot := base.data["sources"].([]any)[0].(map[string]any)["snapshot"].(map[string]any)
	if (snapshot["judge"] != nil) != ready {
		t.Fatal("wrong judge in screen base", snapshot)
	}
	p.readDone(t)
	p.idle(t, p.count.Load())
}

func blockJudgeScreen(t *testing.T, f *judgeAvailabilityFixture, name string) {
	if name == "exhausted" {
		f.provider.accountResult(contractContext(t), "codex", "codex", "cheap-model", codex.Response{}, &codex.ErrModelUnsupported{Status: 404, Body: "unsupported"})
		return
	}
	f.block(t, name)
}

func unblockJudgeScreen(t *testing.T, f *judgeAvailabilityFixture, name string) {
	ctx := contractContext(t)
	if name == "exhausted" {
		f.provider.accountResult(ctx, "codex", "codex", "cheap-model", codex.Response{Status: "completed"}, nil)
		return
	}
	f.provider.keepQueried("codex", codex.Quota{Windows: []codex.QuotaWindow{{Label: "week · cheap", UsedPercent: 0, ResetsAt: time.Now().Add(time.Hour)}}})
}

func checkJudgeScreenChange(t *testing.T, f *judgeAvailabilityFixture, p *judgeScreenProbe, ready bool) {
	batch := screenBatch(t, p.events)
	p.readDone(t)
	rows := screenFind(t, batch, "rows").data
	tables := screenFind(t, batch, "tables").data["tables"].([]any)
	if (rows["judge"] != nil) != ready || !slices.Contains(tables, any("login")) {
		t.Fatal("account change did not reach the screen", rows, tables)
	}
	before := p.count.Load()
	text := servedConsoleText(t, f.handler, "/api/settings")
	var data struct {
		Judge struct {
			Ready  bool     `json:"ready"`
			Unused []string `json:"unused"`
		} `json:"judge"`
	}
	designOK(t, json.Unmarshal([]byte(text), &data))
	if data.Judge.Ready != ready || len(data.Judge.Unused) != 6-3*boolCount(ready) || f.live().Ready() != ready {
		t.Fatal("settings card or execution disagrees with account change", data.Judge, f.live().Ready())
	}
	p.idle(t, before)
}

func caseJudgeScreenSources(t *testing.T) {
	var other projectEntry
	f, first := newJudgeScreenFor(t, true, false, func(f *judgeAvailabilityFixture) {
		writeTestFile(t, f.provider.files["codex"].path, `invalid authentication`)
		other = hostEntry(t, "other")
		hostRegistry(t, projectEntry{Name: "screen", Path: f.project}, other)
	})
	checkJudgeScreenBase(t, first, false)
	second := newJudgeScreenPeer(t, f, first, other.Path)
	checkJudgeScreenBase(t, second, false)
	before := second.count.Load()
	first.control.signals.change(f.project, []string{"tasks"})
	batch := screenBatch(t, first.events)
	first.readDone(t)
	if !slices.Contains(screenFind(t, batch, "tables").data["tables"].([]any), any("tasks")) {
		t.Fatal("project change not delivered", batch)
	}
	second.noDirectChange(t, before)
	first.idle(t, first.count.Load())
	first.control.signals.change(f.project, []string{"login", "tasks"})
	checkJudgeTables(t, first, []any{"login", "tasks"})
	checkJudgeTables(t, second, []any{"login"})
	first.control.signals.change(filepath.Join(t.TempDir(), "missing"), []string{"login", "tasks"})
	checkJudgeTables(t, first, []any{"login"})
	checkJudgeTables(t, second, []any{"login"})
	changeJudgeBoth(t, f, first, second, "/provider/order", `{"provider":"codex","accounts":["codex-2","codex"]}`, true)
	before = second.count.Load()
	postJudgeSetting(t, first, "/provider/order", `{"provider":"codex","accounts":["codex-2","codex"]}`, 200, false)
	second.noDirectChange(t, before)
	f.provider.saveQuota(contractContext(t), "codex-2", codex.Quota{Windows: []codex.QuotaWindow{{Label: "week · cheap", UsedPercent: 100, ResetsAt: time.Now().Add(time.Hour)}}})
	first.changed(t)
	checkJudgeScreenChange(t, f, first, false)
	checkJudgeScreenChange(t, f, second, false)
	changeJudgeBoth(t, f, first, second, "/provider/credits", `{"account":"codex-2","allow":true}`, true)
	before = second.count.Load()
	postJudgeSetting(t, first, "/provider/credits", `{"account":"codex-2","allow":true}`, 200, false)
	second.noDirectChange(t, before)
	changeJudgeBoth(t, f, first, second, "/provider/disconnect", `{"provider":"codex","account":"codex-2"}`, false)
}

func checkJudgeTables(t *testing.T, p *judgeScreenProbe, want []any) {
	batch := screenBatch(t, p.events)
	p.readDone(t)
	got := screenFind(t, batch, "tables").data["tables"].([]any)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("wrong change scope", got, want)
	}
	p.idle(t, p.count.Load())
}

func changeJudgeBoth(t *testing.T, f *judgeAvailabilityFixture, first, second *judgeScreenProbe, path, body string, ready bool) {
	before := second.count.Load()
	postJudgeSetting(t, first, path, body, 200, true)
	second.directChange(t, before)
	checkJudgeScreenChange(t, f, first, ready)
	checkJudgeScreenChange(t, f, second, ready)
}

func caseJudgeScreenSettings(t *testing.T) {
	t.Run("credits", caseJudgeScreenCredits)
	t.Run("order", caseJudgeScreenOrder)
}

func caseJudgeScreenCredits(t *testing.T) {
	f, p := newJudgeScreen(t)
	checkJudgeScreenBase(t, p, true)
	f.block(t, "quota")
	p.changed(t)
	checkJudgeScreenChange(t, f, p, false)
	postJudgeSetting(t, p, "/provider/credits", `{"account":"codex","allow":false}`, 200, false)
	postJudgeSetting(t, p, "/provider/credits", `{"account":"codex","allow":true}`, 200, true)
	checkJudgeScreenChange(t, f, p, true)
	postJudgeSetting(t, p, "/provider/credits", `{"account":"codex","allow":true}`, 200, false)
	postJudgeSetting(t, p, "/provider/credits", `{"account":"unknown","allow":false}`, 400, false)
	postJudgeSetting(t, p, "/provider/credits", `{"account":"codex","allow":"invalid"}`, 400, false)
	postJudgeSetting(t, p, "/provider/credits", `{"account":"codex","allow":false}`, 200, true)
	checkJudgeScreenChange(t, f, p, false)
	path := filepath.Join(settingsDir(), "credits.json")
	designOK(t, os.Remove(path))
	designOK(t, os.Mkdir(path, 0700))
	postJudgeSetting(t, p, "/provider/credits", `{"account":"codex","allow":true}`, 500, false)
	if info, err := os.Stat(path); err != nil || !info.IsDir() || f.live().Ready() {
		t.Fatal("failed credits save changed availability", info, err)
	}
}

func caseJudgeScreenOrder(t *testing.T) {
	f, p := newJudgeScreenFor(t, true, false, func(f *judgeAvailabilityFixture) {
		writeTestFile(t, f.provider.files["codex"].path, `invalid authentication`)
	})
	checkJudgeScreenBase(t, p, false)
	postJudgeSetting(t, p, "/provider/order", `{"provider":"codex","accounts":["codex","codex-2"]}`, 200, false)
	postJudgeSetting(t, p, "/provider/order", `{"provider":"codex","accounts":["codex-2","codex"]}`, 200, true)
	checkJudgeScreenChange(t, f, p, true)
	postJudgeSetting(t, p, "/provider/order", `{"provider":"codex","accounts":["codex-2","codex"]}`, 200, false)
	postJudgeSetting(t, p, "/provider/order", `{"provider":"codex","accounts":["codex","codex"]}`, 400, false)
	checkJudgeOrderWriteFailure(t, p)
	path := filepath.Join(settingsDir(), "accounts.json")
	designOK(t, os.Remove(path))
	designOK(t, os.Mkdir(path, 0700))
	postJudgeSetting(t, p, "/provider/order", `{"provider":"codex","accounts":["codex","codex-2"]}`, 500, false)
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Fatal("failed order save changed the target", info, err)
	}
}

func checkJudgeOrderWriteFailure(t *testing.T, p *judgeScreenProbe) {
	path := filepath.Join(settingsDir(), "accounts.json")
	original, err := os.ReadFile(path)
	designOK(t, err)
	before := p.count.Load()
	failure := errors.New("order write failed")
	calls := 0
	_, status, err := p.control.orderWith([]byte(`{"provider":"codex","accounts":["codex","codex-2"]}`), consoleTarget{}, func(_ string, doc accountOrderDoc) error {
		calls++
		if !slices.Equal(doc["codex"], []string{"codex", "codex-2"}) {
			t.Error("wrong order sent to writer", doc)
		}
		return failure
	})
	if status != 500 || !errors.Is(err, failure) || calls != 1 {
		t.Fatal("order write failure was not returned", status, err, calls)
	}
	p.noDirectChange(t, before)
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("failed order write changed the stored order", string(after), err)
	}
}

func postJudgeSetting(t *testing.T, p *judgeScreenProbe, path, body string, status int, changed bool) {
	before := p.count.Load()
	out := consolePost(p.handler, path, body)
	if out.Code != status {
		t.Fatalf("%s status %d, want %d: %s", path, out.Code, status, out.Body.String())
	}
	if changed {
		p.directChange(t, before)
	} else {
		p.noDirectChange(t, before)
	}
}

func caseJudgeScreenCLIAccounts(t *testing.T) {
	f, p := newJudgeScreen(t)
	checkJudgeScreenBase(t, p, true)
	code, err := judgeAccountCommand(t, f.project, []string{"logout"})
	if code != 0 || err != nil {
		t.Fatal("logout failed", code, err)
	}
	p.changed(t)
	checkJudgeScreenChange(t, f, p, false)
	code, err = judgeAccountCommand(t, f.project, []string{"login"}, loginWriter("codex", "new", ""))
	if code != 0 || err != nil {
		t.Fatal("login failed", code, err)
	}
	p.changed(t)
	checkJudgeScreenChange(t, f, p, true)
	before := p.count.Load()
	code, err = judgeAccountCommand(t, f.project, []string{"logout", "--account", "codex"})
	if code == 0 || err == nil {
		t.Fatal("missing account logout succeeded", code, err)
	}
	p.noDirectChange(t, before)
	before = p.count.Load()
	code, err = judgeAccountCommand(t, f.project, []string{"login"}, loginWriter("xai", "wrong", ""))
	if code == 0 || err == nil {
		t.Fatal("wrong-provider login succeeded", code, err)
	}
	p.noDirectChange(t, before)
	before = p.count.Load()
	code, err = judgeAccountCommand(t, f.project, []string{"login"}, loginWriter("codex", "new", ""))
	if code == 0 || err == nil {
		t.Fatal("duplicate account login succeeded", code, err)
	}
	p.noDirectChange(t, before)
	writeTestFile(t, filepath.Join(settingsDir(), "claude-auth.json"), `{"provider":"claude","api_key":"same-key"}`)
	before = p.count.Load()
	duplicate := func(_ context.Context, path string) error {
		return os.WriteFile(path, []byte(`{"provider":"claude","api_key":"same-key"}`), 0600)
	}
	code, err = judgeAccountCommand(t, f.project, []string{"login", "--provider", "claude"}, duplicate)
	if code != 0 || err != nil {
		t.Fatal("duplicate key login failed", code, err)
	}
	p.noDirectChange(t, before)
}

func judgeAccountCommand(t *testing.T, project string, args []string, login ...func(context.Context, string) error) (int, error) {
	parsed, err := parseArguments(args, project)
	designOK(t, err)
	code, handled, err := dispatchSettingsFree(contractContext(t), parsed, project, io.Discard, io.Discard, login...)
	if !handled {
		t.Fatal("account command was not dispatched", args)
	}
	return code, err
}

func caseJudgeChildStateChanges(t *testing.T) {
	t.Run("Jev notice wire", checkJudgeNoticeWire)
	testHome(t)
	project := t.TempDir()
	notices := make(chan []string, 8)
	stop, err := openChangeHub(func(_ string, tables []string) { notices <- tables }, nil)
	designOK(t, err)
	defer stop()
	state := map[string]json.RawMessage{"value": json.RawMessage("1")}
	designOK(t, writeChildState(project, state))
	checkChildNotice(t, notices, "run.state")
	path := filepath.Join(project, ".theora", "data", "run.state")
	old := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	designOK(t, os.Chtimes(path, old, old))
	designOK(t, writeChildState(project, state))
	sendChange(project, []string{"marker"})
	checkChildNotice(t, notices, "marker")
	info, err := os.Stat(path)
	if err != nil || !info.ModTime().Equal(old) {
		t.Fatal("unchanged state was replaced", info, err)
	}
	state["value"] = json.RawMessage("3")
	designOK(t, writeChildState(project, state))
	checkChildNotice(t, notices, "run.state")
	writeTestFile(t, path, `{"value":2}`)
	designOK(t, writeChildState(project, state))
	checkChildNotice(t, notices, "run.state")
	if err := writeChildState(project, map[string]json.RawMessage{"value": json.RawMessage("{")}); err == nil {
		t.Fatal("invalid state encoded as unchanged")
	}
	bad := filepath.Join(t.TempDir(), ".theora", "data", "run.state")
	designOK(t, os.MkdirAll(bad, 0700))
	if err := writeChildState(filepath.Dir(filepath.Dir(filepath.Dir(bad))), state); err == nil {
		t.Fatal("unreadable state was accepted")
	}
	sendChange(project, []string{"marker"})
	checkChildNotice(t, notices, "marker")
}

func checkJudgeNoticeWire(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()
	var warnings []jevWarning
	var tables [][]string
	go func() {
		defer client.Close()
		for _, raw := range []string{
			`{"jev":{"month":"2026-13","total":1,"cap":1}}`,
			`{"jev":{"month":"2026-06","total":-1,"cap":1}}`,
			`{"jev":{"month":"2026-06","total":1,"cap":0}}`,
			`{"jev":{"month":"2026-06","total":1,"cap":-1}}`,
			`{"jev":{"month":"2026-06","total":1e309,"cap":1}}`,
			`{"jev":{"month":"2026-06","total":1,"cap":1e309}}`,
			`{"jev":{"month":"2026-06","total":0.9,"cap":1},"tables":["must-not-repaint"]}`,
		} {
			if _, err := fmt.Fprintln(client, raw); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	readChanges(server, func(_ string, ts []string) { tables = append(tables, ts) }, func(w jevWarning) { warnings = append(warnings, w) })
	if !reflect.DeepEqual(warnings, []jevWarning{{Month: "2026-06", Total: .9, Cap: 1}}) || len(tables) != 0 {
		t.Fatal("invalid warning accepted or entered tables path", warnings, tables)
	}
}

func checkChildNotice(t *testing.T, notices <-chan []string, want string) {
	select {
	case got := <-notices:
		if !reflect.DeepEqual(got, []string{want}) {
			t.Fatal("unexpected state change", got, want)
		}
	case <-contractContext(t).Done():
		t.Fatal("missing state change", want)
	}
}

func settingsJudge(t *testing.T, h http.Handler) (key, enabled bool) {
	text := servedConsoleText(t, h, "/api/settings")
	if strings.Contains(text, "good-key") {
		t.Fatal("settings leaks the key")
	}
	var settings struct {
		Judge struct {
			Key, Enabled bool
			ConsoleURL   string `json:"console_url"`
		} `json:"judge"`
	}
	if err := json.Unmarshal([]byte(text), &settings); err != nil || settings.Judge.ConsoleURL != judgeConsoleHome {
		t.Fatal(err, settings.Judge.ConsoleURL)
	}
	return settings.Judge.Key, settings.Judge.Enabled
}
