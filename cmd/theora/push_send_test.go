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
	t.Run("bodyless deliveries", checkPushBodyless)
	t.Run("in-flight device skips", checkPushSendInFlight)
	t.Run("independent and cancellation", checkPushSendJoin)
	t.Run("context cancellation", checkPushSendCancel)
}

// pushSends counts deliveries from several send goroutines, which reach transport before taking the store lock.
type pushSends struct {
	mu   sync.Mutex
	come int
}

func (s *pushSends) add() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.come++
}

func (s *pushSends) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.come
}

// The whole notification contract: a new key asks every device for one empty push, and nothing else does.
func checkPushBodyless(t *testing.T) {
	ctx := contractContext(t)
	origin := "https://one.ts.net"
	for _, tc := range []struct {
		name          string
		devices       int
		status        int
		action        func(t *testing.T, p *pushStore, device string)
		wantSends     int
		wantRemaining int
	}{
		{"new key", 2, 201, func(t *testing.T, p *pushStore, _ string) {
			fresh, err := p.recordNotices([]pushNotice{{Key: "turn:1"}})
			if err != nil || !fresh {
				t.Fatalf("new key asked for = %v, %v", fresh, err)
			}
			sendAll(t, ctx, p, fresh)
		}, 2, 2},
		{"recorded key", 1, 201, func(t *testing.T, p *pushStore, _ string) {
			fresh, err := p.recordNotices([]pushNotice{{Key: "turn:1"}})
			designOK(t, err)
			sendAll(t, ctx, p, fresh)
			fresh, err = p.recordNotices([]pushNotice{{Key: "turn:1"}})
			if err != nil || fresh {
				t.Fatalf("recorded key asked for = %v, %v", fresh, err)
			}
			sendAll(t, ctx, p, fresh)
		}, 1, 1},
		{"expired subscription", 1, 410, func(t *testing.T, p *pushStore, _ string) {
			fresh, err := p.recordNotices([]pushNotice{{Key: "turn:1"}})
			designOK(t, err)
			sendAll(t, ctx, p, fresh)
		}, 1, 0},
		{"test action", 1, 201, func(t *testing.T, p *pushStore, device string) {
			if _, code, err := p.test(ctx, origin, device); err != nil || code != 200 {
				t.Fatal(code, err)
			}
		}, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPushStore(t.TempDir())
			var device string
			for i := range tc.devices {
				_, device = addPushDevice(t, p, origin, string(rune('a'+i)))
			}
			sends := &pushSends{}
			p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
				sends.add()
				return &http.Response{StatusCode: tc.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
			})
			tc.action(t, p, device)
			config, _, err := p.config()
			if err != nil || sends.count() != tc.wantSends || len(config.Devices) != tc.wantRemaining {
				t.Fatal("sends", sends.count(), "devices", len(config.Devices), err)
			}
		})
	}
}

func sendAll(t *testing.T, ctx context.Context, p *pushStore, pending bool) {
	t.Helper()
	var wg sync.WaitGroup
	designOK(t, p.sendPending(ctx, &wg, pending))
	awaitGroup(t, &wg)
}

func checkPushSendInFlight(t *testing.T) {
	ctx := contractContext(t)
	p := newPushStore(t.TempDir())
	addPushDevice(t, p, "https://one.ts.net", "a")
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	sends := &pushSends{}
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		sends.add()
		once.Do(func() { close(entered); <-release })
		return &http.Response{StatusCode: 201, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	var first, second sync.WaitGroup
	defer awaitGroup(t, &first)
	defer awaitGroup(t, &second)
	releaseSend := sync.OnceFunc(func() { close(release) })
	defer releaseSend()
	designOK(t, p.sendPending(ctx, &first, true))
	awaitSignal(t, entered)
	designOK(t, p.sendPending(ctx, &second, true))
	releaseSend()
	awaitGroup(t, &first)
	awaitGroup(t, &second)
	if sends.count() != 1 {
		t.Fatalf("in-flight device received another push: %d", sends.count())
	}
}

func checkPushSendCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(contractContext(t))
	p := newPushStore(t.TempDir())
	addPushDevice(t, p, "https://one.ts.net", "a")
	arrived := make(chan struct{})
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		close(arrived)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	var wg sync.WaitGroup
	defer awaitGroup(t, &wg)
	defer cancel()
	designOK(t, p.sendPending(ctx, &wg, true))
	awaitSignal(t, arrived)
	cancel()
	awaitGroup(t, &wg)
	var canceled sync.WaitGroup
	if err := p.sendPending(ctx, &canceled, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled admission: %v", err)
	}
}

func checkPushSendJoin(t *testing.T) {
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	p := newPushStore(t.TempDir())
	origin := "https://one.ts.net"
	_, a := addPushDevice(t, p, origin, "a")
	_, b := addPushDevice(t, p, origin, "b")
	entered := make(chan struct{})
	canceled := make(chan struct{})
	bDone := make(chan struct{})
	var once sync.Once
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/a" {
			close(entered)
			<-r.Context().Done()
			close(canceled)
			return nil, r.Context().Err()
		}
		once.Do(func() { close(bDone) })
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	})
	var wg sync.WaitGroup
	defer awaitGroup(t, &wg)
	defer cancel()
	designOK(t, p.sendPending(ctx, &wg, true))
	awaitSignal(t, entered)
	awaitSignal(t, bDone)
	select {
	case <-canceled:
		t.Fatal("A ended before B completed")
	default:
	}
	if _, code, err := p.unsubscribe(origin, a); err != nil || code != 200 {
		t.Fatal(code, err)
	}
	select {
	case <-canceled:
	default:
		t.Fatal("unsubscribe did not join the send")
	}
	awaitGroup(t, &wg)
	state, code, err := p.status(origin, b)
	if err != nil || code != 200 || state["active"] != true {
		t.Fatal(state, code, err)
	}
}
