package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func caseProjectWakeIsolation(t *testing.T) {
	testHome(t)
	a, _ := executionTestProject(t)
	b, _ := executionTestProject(t)
	signals := newConsoleSignals()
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
	checkWakeEndpoint(t, a, b)
	t.Run("RegisteredEngineWatches", checkProjectWatches)
	t.Run("PendingEngineEndpoint", checkPendingProjectWatch)
	t.Run("OwnedEngineEndpoint", checkOwnedProjectWatch)
}

func checkWakeEndpoint(t *testing.T, a, b string) {
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	woke := make(chan struct{}, 8)
	go port.serve(func() { woke <- struct{}{} })
	defer port.close()
	writeTestFile(t, filepath.Join(a, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	remove, err := publishExecutionEndpoint(a, port)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := remove(); err != nil {
			t.Error(err)
		}
	}()
	endpoint, err := readExecutionEndpoint(a)
	if err != nil || endpoint.Address != port.listener.Addr().String() {
		t.Fatal(endpoint, err)
	}
	conn, err := net.Dial("tcp", endpoint.Address)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, woke)
	for _, mode := range []string{"foreign", "stale", "remote"} {
		broken := endpoint
		switch mode {
		case "foreign":
			broken.Project = b
		case "stale":
			broken.PID++
		case "remote":
			broken.Address = "192.0.2.1:1234"
		}
		data, err := json.Marshal(broken)
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, runtimePath(a, "execution.json"), string(data))
		if _, err := readExecutionEndpoint(a); err == nil {
			t.Fatal("accepted", mode)
		}
	}
}

type projectWatchPort struct {
	port     *wakePort
	accepted chan struct{}
	count    atomic.Int32
	stop     func()
}

func newProjectWatchPort(t *testing.T, project string) *projectWatchPort {
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &projectWatchPort{port: port, accepted: make(chan struct{}, 16)}
	go port.serve(func() { p.count.Add(1); p.accepted <- struct{}{} })
	var once sync.Once
	p.stop = func() { once.Do(port.close) }
	t.Cleanup(p.stop)
	writeTestFile(t, filepath.Join(project, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	remove, err := publishExecutionEndpoint(project, port)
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

func (p *projectWatchPort) clientDone(t *testing.T) <-chan struct{} {
	p.port.mu.Lock()
	defer p.port.mu.Unlock()
	for _, done := range p.port.clients {
		return done
	}
	t.Fatal("missing engine connection")
	return nil
}

func checkProjectWatches(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	a, _ := executionTestProject(t)
	b, _ := executionTestProject(t)
	c, _ := executionTestProject(t)
	ports := []*projectWatchPort{newProjectWatchPort(t, a), newProjectWatchPort(t, b), newProjectWatchPort(t, c)}
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: b}})
	signals := screenSignals(a)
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
	for i, p := range ports[:2] {
		awaitSignal(t, p.accepted)
		awaitSignal(t, notices[i])
	}
	bClosed := ports[1].clientDone(t)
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
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: c}})
	// Registry notices can name a removed project, not just the UI's home project.
	signals.change(b, []string{"projects"})
	awaitSignal(t, ports[2].accepted)
	awaitSignal(t, notices[2])
	awaitSignal(t, bClosed)
	checkWatchEventScope(t, signals, a, c, ports[2])
	stop()
	if take()&2 != 0 {
		t.Fatal("engine connections broadcast an unscoped engine event")
	}
	for i, p := range ports {
		p.stop()
		if got := p.count.Load(); got != 1 {
			t.Fatalf("project %d: %d engine connections, want one independent of browser streams", i, got)
		}
	}
}

func checkPendingProjectWatch(t *testing.T) {
	testHome(t)
	project, _ := executionTestProject(t)
	setEndpointContract(t, project, 0)
	other, _ := executionTestProject(t)
	foreign := newProjectWatchPort(t, other)
	signals := newConsoleSignals()
	own, remove, err := signals.subscribeChanges(project, []string{"run.state"})
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	otherNotice, removeOther, err := signals.subscribeChanges(other, []string{"run.state"})
	if err != nil {
		t.Fatal(err)
	}
	defer removeOther()
	ctx, cancel := context.WithCancel(contractContext(t))
	retry := make(chan time.Time)
	done := make(chan struct{})
	go func() { defer close(done); signals.watchTicks(ctx, project, retry) }()
	defer func() { cancel(); <-done }()
	for _, state := range []string{"missing", "foreign"} {
		if state == "foreign" {
			data, err := os.ReadFile(runtimePath(other, "execution.json"))
			if err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, runtimePath(project, "execution.json"), string(data))
		}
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
			t.Fatalf("%s endpoint produced an engine event before activation", state)
		default:
		}
	}
	setEndpointContract(t, project, 1)
	port := newProjectWatchPort(t, project)
	select {
	case retry <- time.Time{}:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	awaitSignal(t, port.accepted)
	awaitSignal(t, own)
	closed := port.clientDone(t)
	cancel()
	awaitSignal(t, done)
	awaitSignal(t, closed)
	port.stop()
	foreign.stop()
	if port.count.Load() != 1 || foreign.count.Load() != 0 {
		t.Fatalf("own=%d foreign=%d connections", port.count.Load(), foreign.count.Load())
	}
	select {
	case <-otherNotice:
		t.Fatal("pending project or its activation notified the other project")
	default:
	}
}

func checkWatchEventScope(t *testing.T, signals *consoleSignals, a, c string, port *projectWatchPort) {
	own, remove, err := signals.subscribeChanges(c, []string{"run.state"})
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	foreign, removeForeign, err := signals.subscribeChanges(a, []string{"run.state"})
	if err != nil {
		t.Fatal(err)
	}
	defer removeForeign()
	port.stop()
	awaitSignal(t, own)
	select {
	case <-foreign:
		t.Fatal("C engine disconnect notified A")
	default:
	}
}

func checkOwnedProjectWatch(t *testing.T) {
	testHome(t)
	project, _ := executionTestProject(t)
	setEndpointContract(t, project, 0)
	port := newProjectWatchPort(t, project)
	signals := newConsoleSignals()
	ctx, cancel := context.WithCancel(contractContext(t))
	done := make(chan struct{})
	// A published, validated owner endpoint is authoritative even while the DB still
	// reads contract 0. Reusing the CLI resolver would choose 7471 instead of this port.
	go func() { defer close(done); signals.watchTicks(ctx, project, nil) }()
	defer func() { cancel(); <-done }()
	awaitSignal(t, port.accepted)
	closed := port.clientDone(t)
	cancel()
	awaitSignal(t, done)
	awaitSignal(t, closed)
	port.stop()
	if port.count.Load() != 1 {
		t.Fatal("watch did not use the owned endpoint", port.count.Load())
	}
}
