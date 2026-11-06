package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func TestPushWatch(t *testing.T) {
	t.Run("delivery", checkPushSend)
	t.Run("commits and retry", checkPushWatchCommits)
	t.Run("registration", checkPushWatchRegistration)
	t.Run("watch shutdown", checkPushWatchJoin)
	t.Run("home signal", checkPushWatchHome)
	t.Run("encrypted answer", checkPushWatchAnswer)
}

type pushWatchCase struct {
	t                      *testing.T
	ctx                    context.Context
	homeDir, project, b, c string
	home, other, third     *store.Store
	control                *consoleControl
	arrived, release       chan struct{}
	failing                atomic.Bool
}

func newPushWatchCase(t *testing.T, p *pushStore) *pushWatchCase {
	w := &pushWatchCase{t: t, ctx: contractContext(t), homeDir: projectHome(t), arrived: make(chan struct{}), release: make(chan struct{})}
	open := func() (string, *store.Store) {
		path := t.TempDir()
		writeTestFile(t, projectConfigPath(path), `{"project":{"branch":"main"}}`)
		s, err := store.Open(filepath.Join(path, ".theora", "data", "core.sqlite3"))
		designOK(t, err)
		t.Cleanup(func() { designOK(t, s.Close()) })
		return path, s
	}
	w.project, w.home = open()
	w.b, w.other = open()
	w.c, w.third = open()
	writeConsoleSourceRegistry(t, w.homeDir, []projectEntry{{Name: "A", Path: w.project}, {Name: "B", Path: w.b}, {Name: "C", Path: w.c}})
	w.control = newConsoleControl(w.ctx, w.project, "", newConsoleSignals(w.ctx))
	w.control.push = p
	w.control.engineState = func(ctx context.Context, _ string) (consoleRow, error) {
		failing := w.failing.Load()
		select {
		case w.arrived <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		select {
		case <-w.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if failing {
			return consoleRow{"state": "stopped", "stopped_at": "start", "stop_reason": "exit"}, nil
		}
		return consoleRow{}, nil
	}
	return w
}

func (w *pushWatchCase) start() (context.CancelFunc, <-chan error) {
	ctx, cancel := context.WithCancel(w.ctx)
	done := make(chan error, 1)
	go func() { done <- w.control.watchNotices(ctx, w.control.push) }()
	return cancel, done
}

// next waits until one loop round has read its sources and is blocked in its home-state read.
func (w *pushWatchCase) next() {
	w.t.Helper()
	awaitSignal(w.t, w.arrived)
}

func (w *pushWatchCase) proceed() {
	w.t.Helper()
	select {
	case w.release <- struct{}{}:
	case <-w.ctx.Done():
		w.t.Fatal(w.ctx.Err())
	}
}

// round finishes the blocked round, so its record and dispatch are complete when it returns.
func (w *pushWatchCase) round() {
	w.t.Helper()
	w.next()
	w.proceed()
}

func (w *pushWatchCase) commit(project string) {
	w.control.signals.committed(project, []string{"runs"})
}

func (w *pushWatchCase) stop(cancel context.CancelFunc, done <-chan error) {
	w.t.Helper()
	cancel()
	designOK(w.t, awaitSignal(w.t, done))
}

func pushWatchAnswer(t *testing.T, ctx context.Context, s *store.Store, text string) {
	_, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "question"}, time.Now())
	designOK(t, err)
	designOK(t, s.AnswerDesignTurn(ctx, turn, 0, text, store.DesignTurnMeta{}, time.Now()))
}

func pushWatchData(t *testing.T, p *pushStore) pushData {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := p.data()
	designOK(t, err)
	return d
}

// Sources are identified by their registered id, the same key the watcher records.
func pushWatchSource(t *testing.T, dir, name string) consoleProjectSource {
	for _, source := range consoleProjectSources(dir).Sources {
		if source.Name == name {
			return source
		}
	}
	t.Fatalf("unregistered source %q", name)
	return consoleProjectSource{}
}

func pushWatchKey(source consoleProjectSource, key string) string { return source.ID + "\x00" + key }

// pushWatchSends installs a transport that accepts deliveries and reports their arrival.
func pushWatchSends(t *testing.T, ctx context.Context, p *pushStore) func(int) {
	sent := make(chan struct{}, 16)
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		sent <- struct{}{}
		return &http.Response{StatusCode: 201, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	return func(want int) {
		t.Helper()
		for range want {
			select {
			case <-sent:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
}

func checkPushWatchCommits(t *testing.T) {
	ctx := contractContext(t)
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	addPushDevice(t, p, "https://one.ts.net", "a")
	b := pushWatchSource(t, w.b, "B")
	pushWatchAnswer(t, ctx, w.other, "old")
	settle := pushWatchSends(t, ctx, p)
	cancel, done := w.start()
	defer w.stop(cancel, done)
	// The first round records the starting history and asks once for every device.
	w.round()
	if d := pushWatchData(t, p); !d.Keys[pushWatchKey(b, "turn:1")] {
		t.Fatal("history was not recorded", d)
	}
	settle(1)
	pushWatchAnswer(t, ctx, w.other, "new")
	w.commit(w.b)
	w.round()
	d := pushWatchData(t, p)
	if !d.Keys[pushWatchKey(b, "turn:2")] {
		t.Fatal("new answer was not recorded", d)
	}
	settle(1)
	// A repeated commit records nothing new.
	w.commit(w.b)
	w.round()
	settle(0)
	if got := pushWatchData(t, p); !reflect.DeepEqual(got, d) {
		t.Fatal("repeated commit recorded a notice", got)
	}
	// A failed record keeps no key; the next commit for that source retries the record once.
	p.write = func(path string, value any) error {
		if data, ok := value.(pushData); ok && data.Keys[pushWatchKey(b, "turn:3")] {
			return errors.New("write failure")
		}
		return pushWrite(path, value)
	}
	pushWatchAnswer(t, ctx, w.other, "retry")
	w.commit(w.b)
	w.round()
	settle(0)
	if got := pushWatchData(t, p); !reflect.DeepEqual(got, d) {
		t.Fatal("failed record advanced keys", got)
	}
	p.write = pushWrite
	w.commit(w.b)
	w.round()
	settle(1)
	if got := pushWatchData(t, p); !got.Keys[pushWatchKey(b, "turn:3")] {
		t.Fatal("failed source was not retried", got)
	}
	// A source that left the registry is not inspected, and re-adding it records its new key once.
	c := pushWatchSource(t, w.c, "C")
	pushWatchAnswer(t, ctx, w.third, "readded")
	entries := []projectEntry{{Name: "A", Path: w.project}, {Name: "B", Path: w.b}}
	writeConsoleSourceRegistry(t, w.homeDir, entries)
	w.control.signals.change(w.c, []string{"projects"})
	w.round()
	removed := pushWatchData(t, p)
	if removed.Keys[pushWatchKey(c, "turn:1")] {
		t.Fatal("removed source was inspected", removed)
	}
	settle(0)
	writeConsoleSourceRegistry(t, w.homeDir, append(entries, projectEntry{Name: "C", Path: w.c}))
	w.control.signals.change(w.c, []string{"projects"})
	w.round()
	settle(1)
	if got := pushWatchData(t, p); !got.Keys[pushWatchKey(c, "turn:1")] {
		t.Fatal("readded source lost a new key", got)
	}
}

func checkPushWatchRegistration(t *testing.T) {
	ctx := contractContext(t)
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	a := pushWatchSource(t, w.project, "A")
	addPushDevice(t, p, "https://one.ts.net", "prior")
	pushWatchAnswer(t, ctx, w.home, "old")
	settle := pushWatchSends(t, ctx, p)
	h := uiHandlerControl(w.home, w.project, "127.0.0.1:1234", "", w.control.signals, w.control)
	before := pushWatchData(t, p)
	bad := pushAPIRequest(h, "POST", "/settings/push/subscribe", "one.ts.net", pushSubscribeBody(t, "https://invalid.example/x"), nil)
	config, _, err := p.config()
	if bad.Code != 400 || err != nil || len(config.Devices) != 1 || !reflect.DeepEqual(before, pushWatchData(t, p)) {
		t.Fatal("invalid endpoint changed push state", bad.Code, config.Devices)
	}
	cancel, done := w.start()
	defer w.stop(cancel, done)
	// The starting history is recorded once and asks the registered device for one push.
	w.round()
	settle(1)
	registered := pushAPIRequest(h, "POST", "/settings/push/subscribe", "one.ts.net", pushSubscribeBody(t, "https://fcm.googleapis.com/new"), nil)
	if registered.Code != 200 {
		t.Fatal(registered.Code, registered.Body)
	}
	// A new key after the registration reaches every device once; history is never repushed.
	pushWatchAnswer(t, ctx, w.home, "after scan")
	w.commit(w.project)
	w.round()
	settle(2)
	after := pushWatchData(t, p)
	if !after.Keys[pushWatchKey(a, "turn:2")] {
		t.Fatal("registration lost the new notice", after)
	}
	w.commit(w.project)
	w.round()
	settle(0)
	if d := pushWatchData(t, p); !reflect.DeepEqual(d, after) {
		t.Fatal("recorded key was recorded again", d)
	}
}

func checkPushWatchJoin(t *testing.T) {
	ctx := contractContext(t)
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	addPushDevice(t, p, "https://one.ts.net", "a")
	pushWatchAnswer(t, ctx, w.home, "pending")
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-r.Context().Done()
		close(canceled)
		<-release
		return nil, r.Context().Err()
	})
	cancel, done := w.start()
	defer w.stop(cancel, done)
	releaseSend := sync.OnceFunc(func() { close(release) })
	defer releaseSend()
	w.next()
	w.proceed()
	awaitSignal(t, entered)
	cancel()
	awaitSignal(t, canceled)
	select {
	case <-done:
		t.Fatal("watch returned before the send joined")
	default:
	}
	releaseSend()
}

func checkPushWatchAnswer(t *testing.T) {
	ctx := contractContext(t)
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	receiver, auth, _ := pushReceiver(t, p, "a")
	sent := make(chan pushCapture, 4)
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		sent <- capturePush(r)
		return &http.Response{StatusCode: 201, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	cancel, done := w.start()
	stop := sync.OnceFunc(func() { w.stop(cancel, done) })
	defer stop()
	// An empty initial scan must establish the project baseline without a push.
	w.round()
	chat, turn, err := w.home.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "question"}, time.Now())
	designOK(t, err)
	designOK(t, w.home.AnswerDesignTurn(ctx, turn, 0, "answer for this chat", store.DesignTurnMeta{}, time.Now()))
	w.commit(w.project)
	w.round()
	got := awaitSignal(t, sent)
	payload := readPushMessage(t, got, receiver, auth)
	source := pushWatchSource(t, w.project, "A")
	url := fmt.Sprintf("/design/%d?source=%s", chat, source.ID)
	tag := fmt.Sprintf("theora:chat:%s:%d", source.ID, chat)
	if payload != (pushMessage{URL: url, Tag: tag, Body: "answer for this chat", Title: "question"}) {
		t.Fatal("answer payload", payload, got.header)
	}
	w.commit(w.project)
	w.round()
	stop()
	// All sends have joined, so an accidental extra delivery is observable here.
	select {
	case extra := <-sent:
		t.Fatal("extra answer push", extra.header)
	default:
	}
}

func checkPushWatchHome(t *testing.T) {
	ctx := contractContext(t)
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	addPushDevice(t, p, "https://one.ts.net", "a")
	settle := pushWatchSends(t, ctx, p)
	cancel, done := w.start()
	defer w.stop(cancel, done)
	w.round()
	settle(0)
	w.failing.Store(true)
	w.control.signals.engineChanged(w.project)
	w.round()
	settle(1)
	d := pushWatchData(t, p)
	if !d.Keys["\x00engine-stopped:start"] {
		t.Fatal("missing home event", d)
	}
	w.control.signals.engineChanged(w.project)
	w.round()
	settle(0)
}
