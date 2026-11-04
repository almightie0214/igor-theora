package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
)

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
	t.Helper()
	return newJudgeScreenFor(t, false, true, nil)
}

func newJudgeScreenFor(t *testing.T, second, wantReady bool, prepare func(*judgeAvailabilityFixture)) (*judgeAvailabilityFixture, *judgeScreenProbe) {
	t.Helper()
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
	p.watchReads(t)
	p.events = openScreen(t, signals, f.project, "")
	return f, p
}

func waitJudgeScreenTicks(t *testing.T, project string, ticks <-chan string) {
	t.Helper()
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
	t.Helper()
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
	p.watchReads(t)
	p.events = openScreen(t, signals, f.project, "?project="+url.QueryEscape(source.ID))
	return p
}

func (p *judgeScreenProbe) watchReads(t *testing.T) {
	t.Helper()
	select {
	case p.source.read <- struct{}{}:
	case <-contractContext(t).Done():
		t.Fatal("screen read lock was not released")
	}
	defer func() { awaitSignal(t, p.source.read) }()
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
	t.Helper()
	if pending := awaitSignal(t, p.reads); len(pending) != 0 {
		t.Fatal("read caused another screen change", pending)
	}
}

func (p *judgeScreenProbe) idle(t *testing.T, before int32) {
	t.Helper()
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
	t.Helper()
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
	t.Helper()
	select {
	case p.source.read <- struct{}{}:
	case <-contractContext(t).Done():
		t.Fatal("screen read lock was not released")
	}
	p.source.mu.Lock()
	pending := len(p.source.pending)
	busy := p.source.busy
	p.source.mu.Unlock()
	awaitSignal(t, p.source.read)
	if pending != 0 || busy || p.count.Load() != before {
		t.Fatal("unchanged or failed configuration emitted a screen change", pending, busy, before, p.count.Load())
	}
	p.idle(t, before)
}
