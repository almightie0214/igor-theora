package main

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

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
			if strings.HasPrefix(scanner.Text(), "event: ") {
				events <- strings.TrimPrefix(scanner.Text(), "event: ")
			}
		}
	}()
	awaitConsoleEvent(t, events, "changed")
	retry, fallback := make(chan time.Time), make(chan time.Time)
	stopped := make(chan struct{})
	go func() { defer close(stopped); signals.watchTicks(ctx, wake.Addr().String(), retry, fallback) }()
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
	awaitConsoleEvent(t, events, "changed")
	// A tick while connected must not create a fallback change.
	fallback <- time.Unix(60, 0)
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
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
