package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func checkPushDeviceJoin(t *testing.T, origin string) {
	ctx := contractContext(t)
	p := newPushStore(t.TempDir())
	row, code, err := p.subscribe(origin, "https://fcm.googleapis.com/a", noPushBaseline)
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
	go func() { p.test(ctx, origin, id); close(testDone) }()
	waitPushSignal(t, ctx, entered)
	done := make(chan struct{})
	go func() { p.unsubscribe(origin, id); close(done) }()
	waitPushSignal(t, ctx, canceled)
	select {
	case <-done:
		t.Fatal("unsubscribe returned before send finished")
	default:
	}
	row, code, err = p.subscribe(origin, "https://fcm.googleapis.com/a", noPushBaseline)
	if err != nil || code != 200 {
		t.Fatal(code, err)
	}
	close(release)
	waitPushSignal(t, ctx, done)
	waitPushSignal(t, ctx, testDone)
	state, code, err := p.status(origin, id)
	if err != nil || code != 200 || state["active"] != true {
		t.Fatal(state, code, err)
	}
}

func checkPushExpiredOverlap(t *testing.T, origin string) {
	ctx := contractContext(t)
	p := newPushStore(t.TempDir())
	_, id := addPushDevice(t, p, origin, "a")
	type pendingPush struct {
		release chan struct{}
		ctx     context.Context
	}
	arrivals := make(chan pendingPush, 2)
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		flight := pendingPush{release: make(chan struct{}), ctx: r.Context()}
		arrivals <- flight
		<-flight.release
		return &http.Response{StatusCode: 410, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	first, second := make(chan struct{}), make(chan struct{})
	go func() { p.test(ctx, origin, id); close(first) }()
	var firstFlight, secondFlight pendingPush
	select {
	case firstFlight = <-arrivals:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	go func() { p.test(ctx, origin, id); close(second) }()
	select {
	case secondFlight = <-arrivals:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	close(firstFlight.release)
	waitPushSignal(t, ctx, first)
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
	close(secondFlight.release)
	waitPushSignal(t, ctx, second)
	state, code, err = p.status(origin, id)
	if err != nil || code != 200 || state["active"] != true {
		t.Fatalf("late expiration removed new subscription: %v %d %v", state, code, err)
	}
}

func waitPushSignal(t *testing.T, ctx context.Context, ch <-chan struct{}) {
	select {
	case <-ch:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
