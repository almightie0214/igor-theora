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
	row, code, err = p.subscribe(origin, "https://fcm.googleapis.com/a")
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

func waitPushSignal(t *testing.T, ctx context.Context, ch <-chan struct{}) {
	select {
	case <-ch:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
