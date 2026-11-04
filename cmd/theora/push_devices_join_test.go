package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func checkPushDeviceJoin(t *testing.T, origin string) {
	ctx, cancel := context.WithCancel(contractContext(t))
	p := newPushStore(t.TempDir())
	row, code, err := p.subscribe(origin, "https://fcm.googleapis.com/a")
	if err != nil || code != 200 {
		t.Fatal(code, err)
	}
	id := row["device"].(string)
	entered := make(chan struct{})
	canceled := make(chan struct{})
	release := make(chan struct{})
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-r.Context().Done()
		close(canceled)
		<-release
		return &http.Response{StatusCode: 410, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	testDone := make(chan struct{})
	var done chan struct{}
	releaseSend := sync.OnceFunc(func() { close(release) })
	defer func() {
		cancel()
		releaseSend()
		awaitSignal(t, testDone)
		if done != nil {
			awaitSignal(t, done)
		}
	}()
	go func() { p.test(ctx, origin, id); close(testDone) }()
	awaitSignal(t, entered)
	done = make(chan struct{})
	go func() { p.unsubscribe(origin, id); close(done) }()
	awaitSignal(t, canceled)
	select {
	case <-done:
		t.Fatal("unsubscribe returned before send finished")
	default:
	}
	row, code, err = p.subscribe(origin, "https://fcm.googleapis.com/a")
	if err != nil || code != 200 {
		t.Fatal(code, err)
	}
	releaseSend()
	awaitSignal(t, done)
	awaitSignal(t, testDone)
	state, code, err := p.status(origin, id)
	if err != nil || code != 200 || state["active"] != true {
		t.Fatal(state, code, err)
	}
}

func checkPushExpiredOverlap(t *testing.T, origin string) {
	ctx, cancel := context.WithCancel(contractContext(t))
	p := newPushStore(t.TempDir())
	_, id := addPushDevice(t, p, origin, "a")
	type pendingPush struct {
		release func()
		ctx     context.Context
	}
	arrivals := make(chan pendingPush, 2)
	abort := make(chan struct{})
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		release := make(chan struct{})
		flight := pendingPush{release: sync.OnceFunc(func() { close(release) }), ctx: r.Context()}
		arrivals <- flight
		select {
		case <-release:
		case <-abort:
		}
		return &http.Response{StatusCode: 410, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	first := make(chan struct{})
	var second chan struct{}
	t.Cleanup(func() {
		cancel()
		awaitSignal(t, first)
		if second != nil {
			awaitSignal(t, second)
		}
	})
	t.Cleanup(func() { close(abort) })
	go func() { p.test(ctx, origin, id); close(first) }()
	var firstFlight, secondFlight pendingPush
	select {
	case firstFlight = <-arrivals:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	second = make(chan struct{})
	go func() { p.test(ctx, origin, id); close(second) }()
	select {
	case secondFlight = <-arrivals:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	firstFlight.release()
	awaitSignal(t, first)
	select {
	case <-secondFlight.ctx.Done():
	default:
		t.Fatal("expiration did not cancel the other send")
	}
	state, code, err := p.status(origin, id)
	if err != nil || code != 200 || state["active"] != false {
		t.Fatalf("first expiration: %v %d %v", state, code, err)
	}
	_, freshID := addPushDevice(t, p, origin, "a")
	if freshID != id {
		t.Fatal("re-registration changed device id")
	}
	secondFlight.release()
	awaitSignal(t, second)
	state, code, err = p.status(origin, id)
	if err != nil || code != 200 || state["active"] != true {
		t.Fatalf("late expiration removed new subscription: %v %d %v", state, code, err)
	}
}
