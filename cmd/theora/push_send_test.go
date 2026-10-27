package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func checkPushSend(t *testing.T) {
	t.Run("target and restart", checkPushSendTarget)
	t.Run("independent and cancellation", checkPushSendJoin)
	t.Run("context cancellation", checkPushSendCancel)
	t.Run("excluded position failure", checkPushSendPositionFailure)
	t.Run("new event during send", checkPushSendNewEvent)
}

func checkPushSendTarget(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	p := newPushStore(home)
	origin := "https://one.ts.net"
	_, a := addPushDevice(t, p, origin, "a")
	_, b := addPushDevice(t, p, origin, "b")
	var mu sync.Mutex
	calls := map[string]int{}
	status := 201
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		calls[r.URL.Path]++
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	})
	if _, code, err := p.test(ctx, origin, a); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	var wg sync.WaitGroup
	if err := p.sendPending(ctx, &wg, nil); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	d, err := p.data()
	if err != nil || d.Positions[b] != 1 || calls["/b"] != 0 {
		t.Fatalf("target: %+v calls=%v err=%v", d.Positions, calls, err)
	}
	checkPushSendRetry(t, ctx, p, home, a, b, calls, &status)
}

func checkPushSendRetry(t *testing.T, ctx context.Context, p *pushStore, home, a, b string, calls map[string]int, status *int) {
	var wg sync.WaitGroup
	addPushGeneral(t, p)
	*status = 503
	if err := p.sendPending(ctx, &wg, nil); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	d, err := p.data()
	if err != nil || d.Positions[a] != 1 || d.Positions[b] != 1 {
		t.Fatalf("failure: %+v %v", d.Positions, err)
	}
	*status = 201
	p.write = func(string, any) error { return errors.New("write failed") }
	if err := p.sendPending(ctx, &wg, nil); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	d, err = p.data()
	if err != nil || d.Positions[a] != 1 || d.Positions[b] != 1 {
		t.Fatalf("failed recording: %+v %v", d.Positions, err)
	}
	p.write = pushWrite
	if err := p.sendPending(ctx, &wg, nil); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	d, err = newPushStore(home).data()
	if err != nil || d.Positions[a] != 2 || d.Positions[b] != 2 || calls["/b"] != 3 {
		t.Fatalf("restart: %+v calls=%v err=%v", d.Positions, calls, err)
	}
	p = newPushStore(home)
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		t.Error("already sent after restart")
		return nil, errors.New("unexpected")
	})
	if err := p.sendPending(ctx, &wg, nil); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
}

func checkPushSendCancel(t *testing.T) {
	deadline, ok := t.Deadline()
	if !ok {
		t.Fatal("test deadline missing")
	}
	ctx, stop := context.WithDeadline(context.Background(), deadline)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	p := newPushStore(t.TempDir())
	_, a := addPushDevice(t, p, "https://one.ts.net", "a")
	addPushGeneral(t, p)
	arrived := make(chan struct{})
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		close(arrived)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	var wg sync.WaitGroup
	if err := p.sendPending(ctx, &wg, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-arrived:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancel()
	wg.Wait()
	d, err := p.data()
	if err != nil || d.Positions[a] != 0 {
		t.Fatalf("canceled: %+v %v", d.Positions, err)
	}
	if err := p.sendPending(ctx, &wg, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled admission: %v", err)
	}
}

func checkPushSendNewEvent(t *testing.T) {
	ctx := contractContext(t)
	p := newPushStore(t.TempDir())
	_, id := addPushDevice(t, p, "https://one.ts.net", "a")
	addPushGeneral(t, p)
	entered, release, wake := make(chan struct{}), make(chan struct{}), make(chan struct{}, 1)
	var calls int
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return &http.Response{StatusCode: 201, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	var wg sync.WaitGroup
	notify := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	designOK(t, p.sendPending(ctx, &wg, notify))
	waitPushSignal(t, ctx, entered)
	addPushGeneral(t, p)
	designOK(t, p.sendPending(ctx, &wg, notify))
	close(release)
	waitPushSignal(t, ctx, wake)
	wg.Wait()
	designOK(t, p.sendPending(ctx, &wg, notify))
	wg.Wait()
	d, err := p.data()
	if err != nil || d.Positions[id] != 2 || calls != 2 {
		t.Fatal("new event was not delivered", d.Positions, calls, err)
	}
}

func checkPushSendPositionFailure(t *testing.T) {
	p := newPushStore(t.TempDir())
	origin := "https://one.ts.net"
	_, b := addPushDevice(t, p, origin, "b")
	_, a := addPushDevice(t, p, origin, "a")
	d, err := p.data()
	designOK(t, err)
	d.Seq = 1
	d.Journal = []pushNotice{{Seq: 1, Key: "target", Target: a}}
	d.Keys["target"] = true
	designOK(t, p.saveData(d))
	p.write = func(path string, value any) error {
		if state, ok := value.(pushData); ok && state.Positions[b] == 1 {
			return errors.New("position write failed")
		}
		return pushWrite(path, value)
	}
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/a" {
			t.Error("sent excluded device", r.URL.Path)
		}
		return &http.Response{StatusCode: 201, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	var wg sync.WaitGroup
	if err := p.sendPending(context.Background(), &wg, nil); err == nil {
		t.Fatal("position failure was ignored")
	}
	wg.Wait()
	d, err = p.data()
	if err != nil || d.Positions[a] != 1 || d.Positions[b] != 0 {
		t.Fatal("one device blocked another", d.Positions, err)
	}
}

func checkPushSendJoin(t *testing.T) {
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	p := newPushStore(t.TempDir())
	origin := "https://one.ts.net"
	_, a := addPushDevice(t, p, origin, "a")
	_, b := addPushDevice(t, p, origin, "b")
	addPushGeneral(t, p)
	arrived := make(chan struct{})
	canceled := make(chan struct{})
	bSaved := make(chan struct{})
	var saved sync.Once
	p.write = func(path string, value any) error {
		err := pushWrite(path, value)
		if state, ok := value.(pushData); err == nil && ok && state.Positions[b] == 1 {
			saved.Do(func() { close(bSaved) })
		}
		return err
	}
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/a" {
			close(arrived)
			<-r.Context().Done()
			close(canceled)
			return nil, r.Context().Err()
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	})
	var wg sync.WaitGroup
	if err := p.sendPending(ctx, &wg, nil); err != nil {
		t.Fatal(err)
	}
	waitPushSignal(t, ctx, arrived)
	if err := p.sendPending(ctx, &wg, nil); err != nil {
		t.Fatal(err)
	}
	waitPushSignal(t, ctx, bSaved)
	select {
	case <-canceled:
		t.Fatal("A ended before B completed")
	default:
	}
	p.mu.Lock()
	d, err := p.data()
	p.mu.Unlock()
	if err != nil || d.Positions[a] != 0 || d.Positions[b] != 1 {
		t.Fatalf("independent positions: %+v %v", d.Positions, err)
	}
	if _, code, err := p.unsubscribe(origin, a); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	select {
	case <-canceled:
	default:
		t.Fatal("unsubscribe did not join the send")
	}
	wg.Wait()
	d, err = p.data()
	if err != nil || d.Positions[a] != 0 || d.Positions[b] != 1 {
		t.Fatalf("positions: %+v %v", d.Positions, err)
	}
}
