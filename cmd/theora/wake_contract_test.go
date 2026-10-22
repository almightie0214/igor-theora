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
)

func caseProjectWakeIsolation(t *testing.T) {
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

func checkProjectWatches(t *testing.T) {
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
	stop, err := signals.watchProjects(ctx, a, "")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	for i, p := range ports[:2] {
		awaitSignal(t, p.accepted)
		awaitSignal(t, notices[i])
	}
	ports[1].port.mu.Lock()
	var bClosed <-chan struct{}
	for _, done := range ports[1].port.clients {
		bClosed = done
	}
	ports[1].port.mu.Unlock()
	if bClosed == nil {
		t.Fatal("missing B engine connection before any browser")
	}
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
