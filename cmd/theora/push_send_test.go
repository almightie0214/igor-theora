package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func checkPushSend(t *testing.T) {
	t.Run("bodyless deliveries", checkPushBodyless)
	t.Run("in-flight device skips", checkPushSendInFlight)
	t.Run("independent and cancellation", checkPushSendJoin)
	t.Run("context cancellation", checkPushSendCancel)
	t.Run("cancelled flight admission", checkPushCancelledFlight)
	t.Run("encrypted conversations", checkPushChatSend)
	t.Run("queued replacement and shutdown", checkPushQueue)
	t.Run("empty outbox", checkPushSendEmpty)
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

// General notices and test actions remain bodyless.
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
			designOK(t, p.recordNotices([]pushNotice{{Key: "turn:1"}}))
			sendAll(t, ctx, p)
		}, 2, 2},
		{"recorded key", 1, 201, func(t *testing.T, p *pushStore, _ string) {
			designOK(t, p.recordNotices([]pushNotice{{Key: "turn:1"}}))
			sendAll(t, ctx, p)
			designOK(t, p.recordNotices([]pushNotice{{Key: "turn:1"}}))
			sendAll(t, ctx, p)
		}, 1, 1},
		{"expired subscription", 1, 410, func(t *testing.T, p *pushStore, _ string) {
			designOK(t, p.recordNotices([]pushNotice{{Key: "turn:1"}}))
			sendAll(t, ctx, p)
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
			captures := make(chan pushCapture, 16)
			p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
				captures <- capturePush(r)
				sends.add()
				return &http.Response{StatusCode: tc.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
			})
			tc.action(t, p, device)
			close(captures)
			for c := range captures {
				designOK(t, c.err)
				if len(c.body) != 0 || c.header.Get("Content-Encoding") != "" || c.header.Get("Topic") != "" {
					t.Fatal("general/test push carried a payload", c.header, c.body)
				}
			}
			config, _, err := p.config()
			if err != nil || sends.count() != tc.wantSends || len(config.Devices) != tc.wantRemaining {
				t.Fatal("sends", sends.count(), "devices", len(config.Devices), err)
			}
		})
	}
}

func sendAll(t *testing.T, ctx context.Context, p *pushStore) {
	t.Helper()
	var wg sync.WaitGroup
	designOK(t, p.sendPending(ctx, &wg))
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
	designOK(t, p.recordNotices([]pushNotice{{Key: "first"}}))
	designOK(t, p.sendPending(ctx, &first))
	awaitSignal(t, entered)
	designOK(t, p.recordNotices([]pushNotice{{Key: "second"}}))
	designOK(t, p.sendPending(ctx, &second))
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
	designOK(t, p.recordNotices([]pushNotice{{Key: "first"}}))
	designOK(t, p.sendPending(ctx, &wg))
	awaitSignal(t, arrived)
	cancel()
	awaitGroup(t, &wg)
	var canceled sync.WaitGroup
	designOK(t, p.recordNotices([]pushNotice{{Key: "canceled"}}))
	if err := p.sendPending(ctx, &canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled admission: %v", err)
	}
}

func checkPushCancelledFlight(t *testing.T) {
	for _, tc := range []struct {
		name string
		chat int64
		test bool
	}{
		{"unsubscribe conversation", 1, false},
		{"unsubscribe general", 0, false},
		{"cancel test", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) { checkPushCancelledFlightCase(t, tc.chat, tc.test) })
	}
}

func checkPushCancelledFlightCase(t *testing.T, chat int64, test bool) {
	ctx := contractContext(t)
	firstCtx, cancel := context.WithCancel(ctx)
	p := newPushStore(t.TempDir())
	receiver, auth, id := pushReceiver(t, p, "a")
	origin := "https://one.ts.net"
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	captures := make(chan pushCapture, 8)
	var once sync.Once
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		first := false
		once.Do(func() { first = true })
		if first {
			close(entered)
			<-r.Context().Done()
			close(canceled)
			<-release
			return nil, r.Context().Err()
		}
		captures <- capturePush(r)
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	var first, next, action sync.WaitGroup
	releaseSend := sync.OnceFunc(func() { close(release) })
	defer func() {
		cancel()
		releaseSend()
		awaitGroup(t, &first)
		awaitGroup(t, &next)
		awaitGroup(t, &action)
	}()
	project := strings.Repeat("a", 64)
	designOK(t, p.recordNotices([]pushNotice{{Project: project, Key: "project", Baseline: true}}))
	result := make(chan int, 1)
	if test {
		action.Add(1)
		go func() {
			defer action.Done()
			_, code, _ := p.test(firstCtx, origin, id)
			result <- code
		}()
	} else {
		designOK(t, p.recordNotices([]pushNotice{{Project: project, Key: "first", Chat: chat, Text: "first"}}))
		designOK(t, p.sendPending(firstCtx, &first))
	}
	awaitSignal(t, entered)
	if test {
		cancel()
	} else {
		action.Add(1)
		go func() {
			defer action.Done()
			_, code, _ := p.unsubscribe(origin, id)
			result <- code
		}()
	}
	awaitSignal(t, canceled)
	if !test {
		var freshID string
		receiver, auth, freshID = pushReceiver(t, p, "a")
		if freshID != id {
			t.Fatal("re-registration changed device id")
		}
	}
	designOK(t, p.recordNotices([]pushNotice{{Project: project, Key: "next", Chat: chat, Text: "next"}}))
	designOK(t, p.sendPending(ctx, &next))
	awaitGroup(t, &next)
	// The old transport is still held: a live sender must already have delivered the new notice.
	if len(captures) != 1 {
		t.Fatalf("new deliveries while canceled transport is held: got %d, want 1", len(captures))
	}
	releaseSend()
	awaitGroup(t, &first)
	awaitGroup(t, &action)
	wantCode := http.StatusOK
	if test {
		wantCode = http.StatusBadGateway
	}
	if code := awaitSignal(t, result); code != wantCode {
		t.Fatal("canceled action status", code, "want", wantCode)
	}
	close(captures)
	if len(captures) != 1 {
		t.Fatal("new notice was not delivered exactly once", len(captures))
	}
	c := <-captures
	designOK(t, c.err)
	if chat != 0 {
		if message := readPushMessage(t, c, receiver, auth); message.Body != "next" || message.Tag != "theora:chat:"+project+":1" {
			t.Fatal("wrong conversation notice", message)
		}
	} else if len(c.body) != 0 || c.header.Get("Topic") != "" {
		t.Fatal("general notice carried a payload", c.header, c.body)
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
	designOK(t, p.recordNotices([]pushNotice{{Key: "first"}}))
	designOK(t, p.sendPending(ctx, &wg))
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

func checkPushSendEmpty(t *testing.T) {
	p := newPushStore(t.TempDir())
	path := filepath.Join(p.home, "config")
	designOK(t, os.MkdirAll(path, 0700))
	designOK(t, os.WriteFile(filepath.Join(path, "push.json"), []byte("broken"), 0600))
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("empty outbox reached transport")
	})
	var wg sync.WaitGroup
	designOK(t, p.sendPending(t.Context(), &wg))
	awaitGroup(t, &wg)
}

type pushCapture struct {
	path   string
	header http.Header
	body   []byte
	err    error
}

func capturePush(r *http.Request) pushCapture {
	c := pushCapture{path: r.URL.Path, header: r.Header.Clone()}
	if r.Body != nil {
		c.body, c.err = io.ReadAll(r.Body)
	}
	return c
}

func pushReceiver(t *testing.T, p *pushStore, name string) (*ecdh.PrivateKey, []byte, string) {
	t.Helper()
	receiver, err := ecdh.P256().GenerateKey(rand.Reader)
	designOK(t, err)
	auth := make([]byte, 16)
	_, err = rand.Read(auth)
	designOK(t, err)
	row, code, err := p.subscribe("https://one.ts.net", "https://fcm.googleapis.com/"+name,
		base64.RawURLEncoding.EncodeToString(receiver.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(auth))
	if code != 200 || err != nil {
		t.Fatal(code, err)
	}
	return receiver, auth, row["device"].(string)
}

func readPushMessage(t *testing.T, c pushCapture, receiver *ecdh.PrivateKey, auth []byte) pushMessage {
	t.Helper()
	designOK(t, c.err)
	if c.header.Get("Content-Encoding") != "aes128gcm" || c.header.Get("Content-Type") != "application/octet-stream" {
		t.Fatal(c.header)
	}
	var raw map[string]string
	designOK(t, json.Unmarshal(decryptPushTest(t, c.body, receiver, auth), &raw))
	keys := []string{"url", "title", "body", "tag"}
	if len(raw) != len(keys) {
		t.Fatal(raw)
	}
	for _, key := range keys {
		if _, ok := raw[key]; !ok {
			t.Fatal("missing payload field", key)
		}
	}
	message := pushMessage{URL: raw["url"], Title: raw["title"], Body: raw["body"], Tag: raw["tag"]}
	sum := sha256.Sum256([]byte(message.Tag))
	if c.header.Get("Topic") != base64.RawURLEncoding.EncodeToString(sum[:24]) {
		t.Fatal("wrong topic", c.header)
	}
	return message
}

func checkPushChatSend(t *testing.T) {
	p := newPushStore(t.TempDir())
	type recipient struct {
		key  *ecdh.PrivateKey
		auth []byte
	}
	recipients := map[string]recipient{}
	for _, name := range []string{"a", "b"} {
		key, auth, _ := pushReceiver(t, p, name)
		recipients["/"+name] = recipient{key, auth}
	}
	captures := make(chan pushCapture, 4)
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		captures <- capturePush(r)
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	project := strings.Repeat("a", 64)
	designOK(t, p.recordNotices([]pushNotice{{Project: project, Key: "project", Baseline: true}}))
	designOK(t, p.recordNotices([]pushNotice{
		{Project: project, Key: "turn:1", Chat: 1, Title: "one", Text: "first"},
		{Project: project, Key: "turn:2", Chat: 2, Title: "two", Text: "second"},
	}))
	sendAll(t, contractContext(t), p)
	close(captures)
	got := map[string][]pushMessage{}
	for c := range captures {
		receiver := recipients[c.path]
		got[c.path] = append(got[c.path], readPushMessage(t, c, receiver.key, receiver.auth))
	}
	want := []pushMessage{
		{URL: "/design/1?source=" + project, Title: "one", Body: "first", Tag: "theora:chat:" + project + ":1"},
		{URL: "/design/2?source=" + project, Title: "two", Body: "second", Tag: "theora:chat:" + project + ":2"},
	}
	for path := range recipients {
		if !reflect.DeepEqual(got[path], want) {
			t.Fatal(path, got[path], want)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, flights := range p.flights {
		if len(flights) != 0 {
			t.Fatal("sender survived empty queue", id)
		}
	}
}

func checkPushQueue(t *testing.T) {
	for _, mode := range []string{"replace", "unsubscribe", "expire"} {
		t.Run(mode, func(t *testing.T) { checkPushQueueCase(t, mode) })
	}
}

func checkPushQueueCase(t *testing.T, mode string) {
	ctx, cancel := context.WithCancel(contractContext(t))
	p := newPushStore(t.TempDir())
	receiver, auth, id := pushReceiver(t, p, "a")
	captures := make(chan pushCapture, 8)
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		captures <- capturePush(r)
		once.Do(func() {
			close(entered)
			select {
			case <-release:
			case <-r.Context().Done():
			}
		})
		status := 201
		if mode == "expire" {
			status = 410
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	var wg sync.WaitGroup
	releaseSend := sync.OnceFunc(func() { close(release) })
	defer func() { cancel(); releaseSend(); awaitGroup(t, &wg) }()
	project := strings.Repeat("a", 64)
	designOK(t, p.recordNotices([]pushNotice{{Project: project, Key: "project", Baseline: true}}))
	for i, text := range []string{"first", "middle", "latest"} {
		designOK(t, p.recordNotices([]pushNotice{{Project: project, Key: fmt.Sprint("turn:", i), Chat: 1, Text: text}}))
		designOK(t, p.sendPending(ctx, &wg))
		if i == 0 {
			awaitSignal(t, entered)
		}
	}
	if mode == "unsubscribe" {
		_, code, err := p.unsubscribe("https://one.ts.net", id)
		if err != nil || code != 200 {
			t.Fatal(code, err)
		}
	}
	releaseSend()
	awaitGroup(t, &wg)
	close(captures)
	var bodies []string
	for c := range captures {
		bodies = append(bodies, readPushMessage(t, c, receiver, auth).Body)
	}
	want := []string{"first"}
	if mode == "replace" {
		want = append(want, "latest")
	}
	if !reflect.DeepEqual(bodies, want) {
		t.Fatal(mode, bodies, want)
	}
	c, _, err := p.config()
	designOK(t, err)
	if (len(c.Devices) == 0) != (mode != "replace") {
		t.Fatal(mode, c.Devices)
	}
}
