package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConsoleEventsProject(t *testing.T) {
	a, sa, b, _, id, control, _ := consoleExecutionFixture(t)
	port, accepted := consoleEventsProjectPort(t, b)
	own, ownAccepted := consoleEventsProjectPort(t, a)
	ownID := consoleProjectSources(a).Sources[0].ID
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = uiHandlerControl(sa, a, server.Listener.Addr().String(), control.wake, control.signals, control)
	server.Start()
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/events?project="+id+","+ownID, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal(response.Status)
	}
	awaitSignal(t, accepted)
	awaitSignal(t, ownAccepted)
	events := make(chan string, 20)
	go func() {
		scanner := bufio.NewScanner(response.Body)
		for scanner.Scan() {
			if event := strings.TrimPrefix(scanner.Text(), "event: "); event == "changed" || event == "engine" || event == "ui" {
				events <- event
			}
		}
		close(events)
	}()
	awaitConsoleEvent(t, events, "changed")
	for _, source := range []*wakePort{port, own} {
		source.close()
		awaitConsoleProjectChange(t, events)
	}
	checkConsoleProjectStreamClosed(t, cancel, events, port, own)
	for _, query := range []string{"project=missing", "project=" + id + "&project=" + id, "project=" + id + "&extra=1"} {
		r, err := server.Client().Get(server.URL + "/events?" + query)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != 400 {
			t.Fatal(query, r.Status)
		}
	}
}

func consoleEventsProjectPort(t *testing.T, project string) (*wakePort, <-chan struct{}) {
	port, err := openWakePort("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	accepted := make(chan struct{}, 1)
	go port.serve(func() {
		select {
		case accepted <- struct{}{}:
		default:
		}
	})
	t.Cleanup(port.close)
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
	return port, accepted
}

func awaitConsoleProjectChange(t *testing.T, events <-chan string) {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case event := <-events:
			if event == "changed" {
				return
			}
		case <-timer.C:
			t.Fatal("external engine tick did not reach the project stream")
		}
	}
}

func checkConsoleProjectStreamClosed(t *testing.T, cancel context.CancelFunc, events <-chan string, ports ...*wakePort) {
	cancel()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
closed:
	for {
		select {
		case _, open := <-events:
			if !open {
				break closed
			}
		case <-timer.C:
			t.Fatal("project stream did not close")
		}
	}
	for _, port := range ports {
		deadline := time.Now().Add(time.Second)
		for {
			port.tick()
			port.mu.Lock()
			clients := len(port.clients)
			port.mu.Unlock()
			if clients == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("project stream retained its engine connection")
			}
			time.Sleep(time.Millisecond)
		}
	}
}

func TestConsoleEventsStreamOnWake(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	signals := newConsoleSignals()
	wake, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer wake.Close()
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = uiHandlerSignals(s, dir, server.Listener.Addr().String(), wake.Addr().String(), signals)
	server.Start()
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(resp.Status, resp.Header)
	}
	events := make(chan string, 20)
	go func() {
		defer close(events)
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			if event := strings.TrimPrefix(scanner.Text(), "event: "); event == "changed" || event == "engine" || event == "ui" {
				events <- event
			}
		}
	}()
	awaitConsoleEvent(t, events, "changed")
	retry, fallback := make(chan time.Time), make(chan time.Time)
	stopped := make(chan struct{})
	go func() { defer close(stopped); signals.watchTicks(ctx, dir, wake.Addr().String(), retry, fallback) }()
	conn, err := wake.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	awaitConsoleEvent(t, events, "changed")
	awaitConsoleEvent(t, events, "engine")
	if _, err := conn.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	signals.change(dir, []string{"tasks"})
	awaitConsoleEvent(t, events, "changed")
	// A tick while connected must not create a fallback change.
	fallback <- time.Unix(60, 0)
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	awaitConsoleEvent(t, events, "changed")
	awaitConsoleEvent(t, events, "engine")
	for _, seconds := range []int64{120, 180} {
		fallback <- time.Unix(seconds, 0)
		awaitConsoleEvent(t, events, "changed")
	}
	retry <- time.Unix(190, 0)
	next, err := wake.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	awaitConsoleEvent(t, events, "changed")
	awaitConsoleEvent(t, events, "engine")
	cancel()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("watch did not stop")
	}
}

func awaitConsoleEvent(t *testing.T, events <-chan string, want string) {
	select {
	case got := <-events:
		if got != want {
			t.Fatalf("event %q, want %q", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("waiting for %s", want)
	}
}

func TestConsoleSignalsBroadcastAndDetach(t *testing.T) {
	t.Parallel()
	signals := newConsoleSignals()
	a, takeA, removeA := signals.subscribe()
	b, takeB, removeB := signals.subscribe()
	defer removeB()
	<-a
	takeA()
	<-b
	takeB()
	signals.publish(1)
	signals.publish(2)
	<-a
	<-b
	if takeA() != 3 || takeB() != 3 {
		t.Fatal("subscribers lost change bits")
	}
	removeA()
	signals.publish(1)
	<-b
	if takeB() != 1 {
		t.Fatal("second subscriber not notified")
	}
	signals.mu.Lock()
	defer signals.mu.Unlock()
	if len(signals.listeners) != 1 {
		t.Fatal("detached listener retained")
	}
}
