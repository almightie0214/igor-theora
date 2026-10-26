package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func caseProjectWakeIsolation(t *testing.T) {
	testHome(t)
	a, _ := executionTestProject(t)
	b, _ := executionTestProject(t)
	signals := newConsoleSignals(t.Context())
	for _, project := range []string{a, b} {
		own, remove, err := signals.subscribeChanges(project, []string{"tasks"})
		if err != nil {
			t.Fatal(err)
		}
		other := a
		if project == a {
			other = b
		}
		foreign, removeForeign, err := signals.subscribeChanges(other, []string{"tasks"})
		if err != nil {
			t.Fatal(err)
		}
		signals.change(project, []string{"tasks"})
		awaitSignal(t, own)
		select {
		case <-foreign:
			t.Fatal("notified other project")
		default:
		}
		remove()
		signals.change(project, []string{"tasks"})
		select {
		case <-own:
			t.Fatal("notified removed subscription")
		default:
		}
		removeForeign()
	}
	t.Run("HomeEngineWatch", checkHomeWatch)
	t.Run("PendingHomeEndpoint", checkPendingHomeWatch)
}

type engineWatchPort struct {
	port     *wakePort
	accepted chan struct{}
	count    atomic.Int32
	stop     func()
}

func newEngineWatchPort(t *testing.T) *engineWatchPort {
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &engineWatchPort{port: port, accepted: make(chan struct{}, 16)}
	go port.serve(func() { p.count.Add(1); p.accepted <- struct{}{} })
	var once sync.Once
	p.stop = func() { once.Do(port.close) }
	t.Cleanup(p.stop)
	remove, err := publishExecutionEndpoint(port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := remove(); err != nil {
			t.Error(err)
		}
	})
	return p
}

func (p *engineWatchPort) clientDone(t *testing.T) <-chan struct{} {
	p.port.mu.Lock()
	defer p.port.mu.Unlock()
	for _, done := range p.port.clients {
		return done
	}
	t.Fatal("missing engine connection")
	return nil
}

func checkHomeWatch(t *testing.T) {
	testHome(t)
	home := projectHome(t)
	a, _ := executionTestProject(t)
	b, _ := executionTestProject(t)
	c, _ := executionTestProject(t)
	port := newEngineWatchPort(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	signals := screenSignals(t.Context(), a)
	var notices []<-chan struct{}
	for _, project := range []string{a, b, c} {
		notice, remove, err := signals.subscribeChanges(project, []string{"run.state"})
		if err != nil {
			t.Fatal(err)
		}
		defer remove()
		notices = append(notices, notice)
	}
	ch, take, remove := signals.subscribe()
	defer remove()
	<-ch
	take()
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	stop, err := signals.watchProjects(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	awaitSignal(t, port.accepted)
	for _, notice := range notices[:2] {
		awaitSignal(t, notice)
	}
	closed := port.clientDone(t)
	registry := consoleProjectSources(a)
	current, err := registry.resolve("")
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := registry.resolve(registry.Sources[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("MultipleStreams", func(t *testing.T) {
		for _, query := range []string{"", "?project=" + foreign.ID, "?project=" + current.ID + "," + foreign.ID} {
			if event := nextScreen(t, openScreen(t, signals, a, query)); event.event != "base" {
				t.Fatal(event)
			}
		}
	})
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}, {Path: c}})
	signals.change(b, []string{"projects"})
	port.stop()
	for _, notice := range notices {
		awaitSignal(t, notice)
	}
	awaitSignal(t, closed)
	stop()
	if take()&2 != 0 {
		t.Fatal("engine connection broadcast an unscoped engine event")
	}
	if got := port.count.Load(); got != 1 {
		t.Fatalf("%d engine connections, want one independent of browser streams and registry changes", got)
	}
}

func checkPendingHomeWatch(t *testing.T) {
	testHome(t)
	project, _ := executionTestProject(t)
	setEndpointContract(t, project, 0)
	signals := newConsoleSignals(t.Context())
	own, remove, err := signals.subscribeChanges(project, []string{"run.state"})
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	ctx, cancel := context.WithCancel(contractContext(t))
	retry := make(chan time.Time)
	done := make(chan struct{})
	go func() { defer close(done); signals.watchTicks(ctx, project, retry) }()
	defer func() { cancel(); <-done }()
	// The second send joins the preceding dial attempt, not a wall-clock silence window.
	for range 2 {
		select {
		case retry <- time.Time{}:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	select {
	case <-own:
		t.Fatal("missing home endpoint produced an engine event")
	default:
	}
	port := newEngineWatchPort(t)
	select {
	case retry <- time.Time{}:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// Home ownership is independent of the project's execution contract.
	awaitSignal(t, port.accepted)
	awaitSignal(t, own)
	closed := port.clientDone(t)
	cancel()
	awaitSignal(t, done)
	awaitSignal(t, closed)
	port.stop()
	if port.count.Load() != 1 {
		t.Fatal("watch did not use the home endpoint", port.count.Load())
	}
}
