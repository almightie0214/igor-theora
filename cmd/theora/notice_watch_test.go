package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestPushWatch(t *testing.T) {
	t.Run("delivery", checkPushSend)
	t.Run("commits and retry", checkPushWatchCommits)
	t.Run("registration race", checkPushWatchRegistration)
	t.Run("watch shutdown", checkPushWatchJoin)
	t.Run("home signal", checkPushWatchHome)
	t.Run("Jev journal retry", checkPushWatchJev)
}

type pushWatchCase struct {
	t                      *testing.T
	ctx                    context.Context
	homeDir, project, b, c string
	home, other, third     *store.Store
	control                *consoleControl
	ticks                  chan time.Time
	arrived, release       chan struct{}
	failing                atomic.Bool
}

func newPushWatchCase(t *testing.T, p *pushStore) *pushWatchCase {
	w := &pushWatchCase{t: t, ctx: contractContext(t), homeDir: projectHome(t), ticks: make(chan time.Time), arrived: make(chan struct{}), release: make(chan struct{})}
	if deadline, ok := t.Deadline(); ok {
		ctx, cancel := context.WithDeadline(w.ctx, deadline.Add(-time.Second))
		t.Cleanup(cancel)
		w.ctx = ctx
	}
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
			return consoleRow{"restart_failing": &parentRestartFailing{At: "start", Count: 3}}, nil
		}
		return consoleRow{}, nil
	}
	return w
}

func (w *pushWatchCase) start() (context.CancelFunc, <-chan error) {
	ctx, cancel := context.WithCancel(w.ctx)
	done := make(chan error, 1)
	go func() { done <- w.control.watchNoticeTicks(ctx, w.control.push, w.ticks) }()
	return cancel, done
}

func (w *pushWatchCase) next() { waitPushSignal(w.t, w.ctx, w.arrived) }
func (w *pushWatchCase) proceed() {
	select {
	case w.release <- struct{}{}:
	case <-w.ctx.Done():
		w.t.Fatal(w.ctx.Err())
	}
}
func (w *pushWatchCase) tick() {
	w.proceed()
	w.tickIdle()
}
func (w *pushWatchCase) tickIdle() {
	for {
		select {
		case w.ticks <- time.Time{}:
			w.next()
			return
		case <-w.arrived:
			w.proceed()
		case <-w.ctx.Done():
			w.t.Fatal(w.ctx.Err())
		}
	}
}
func (w *pushWatchCase) sent(ch <-chan struct{}) {
	for {
		select {
		case <-ch:
			return
		case <-w.arrived:
			w.proceed()
		case <-w.ctx.Done():
			w.t.Fatal(w.ctx.Err())
		}
	}
}

func (w *pushWatchCase) commit(project string) {
	w.control.signals.committed(project, []string{"runs"})
}
func (w *pushWatchCase) stop(cancel context.CancelFunc, done <-chan error) {
	cancel()
	wait := context.WithoutCancel(w.ctx)
	if deadline, ok := w.t.Deadline(); ok {
		var stop context.CancelFunc
		wait, stop = context.WithDeadline(wait, deadline)
		defer stop()
	}
	select {
	case err := <-done:
		designOK(w.t, err)
	case <-wait.Done():
		w.t.Fatal(wait.Err())
	}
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

func checkPushWatchCommits(t *testing.T) {
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	_, _ = addPushDevice(t, p, "https://one.ts.net", "a")
	pushWatchAnswer(t, w.ctx, w.other, "old")
	sent := make(chan struct{}, 8)
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		sent <- struct{}{}
		return &http.Response{StatusCode: 201, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	var fail atomic.Bool
	p.write = func(path string, value any) error {
		if d, ok := value.(pushData); ok && fail.Load() {
			for _, row := range d.Journal {
				if row.Body == "retry" {
					return errors.New("write failure")
				}
			}
		}
		return pushWrite(path, value)
	}
	cancel, done := w.start()
	defer w.stop(cancel, done)
	w.next()
	if d := pushWatchData(t, p); d.Seq != 0 {
		t.Fatal("history was not baselined", d)
	}
	pushWatchAnswer(t, w.ctx, w.other, "new")
	w.commit(w.b)
	w.proceed()
	w.sent(sent)
	w.tickIdle()
	d := pushWatchData(t, p)
	if len(d.Journal) != 1 || d.Journal[0].Body != "new" || d.Journal[0].Project == "" {
		t.Fatal(d)
	}
	w.commit(w.b)
	w.tick()
	if got := pushWatchData(t, p); got.Seq != d.Seq {
		t.Fatal("duplicate commit created notice", got)
	}
	fail.Store(true)
	pushWatchAnswer(t, w.ctx, w.other, "retry")
	w.commit(w.b)
	w.tick()
	if got := pushWatchData(t, p); got.Seq != d.Seq {
		t.Fatal("failed record advanced", got)
	}
	fail.Store(false)
	w.commit(w.project)
	w.proceed()
	w.sent(sent)
	w.tickIdle()
	if got := pushWatchData(t, p); got.Seq != d.Seq+1 || got.Journal[1].Body != "retry" {
		t.Fatal("failed source was not retried", got)
	}
	pushWatchAnswer(t, w.ctx, w.third, "safety")
	w.tick()
	w.proceed()
	w.sent(sent)
	w.tickIdle()
	if got := pushWatchData(t, p); got.Journal[len(got.Journal)-1].Body != "safety" {
		t.Fatal("safety tick missed change", got)
	}
	entries := []projectEntry{{Name: "A", Path: w.project}, {Name: "B", Path: w.b}}
	writeConsoleSourceRegistry(t, w.homeDir, entries)
	w.control.signals.change(w.c, []string{"projects"})
	w.tick()
	before := pushWatchData(t, p).Seq
	pushWatchAnswer(t, w.ctx, w.third, "readded")
	w.commit(w.c)
	w.tick()
	if got := pushWatchData(t, p); got.Seq != before {
		t.Fatal("removed source was inspected", got)
	}
	writeConsoleSourceRegistry(t, w.homeDir, append(entries, projectEntry{Name: "C", Path: w.c}))
	w.control.signals.change(w.c, []string{"projects"})
	w.proceed()
	w.sent(sent)
	w.tickIdle()
	if got := pushWatchData(t, p); got.Seq != before+1 || got.Journal[len(got.Journal)-1].Body != "readded" {
		t.Fatal("readded source lost a new event", got)
	}
}

func checkPushWatchHome(t *testing.T) {
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	_, _ = addPushDevice(t, p, "https://one.ts.net", "a")
	sent := make(chan struct{}, 2)
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		sent <- struct{}{}
		return &http.Response{StatusCode: 201, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	cancel, done := w.start()
	defer w.stop(cancel, done)
	w.next()
	w.tick()
	w.proceed()
	w.failing.Store(true)
	w.control.signals.engineChanged(w.project)
	w.sent(sent)
	w.tickIdle()
	d := pushWatchData(t, p)
	if len(d.Journal) != 1 || d.Journal[0].Key != "restart-failing:start" || d.Journal[0].Project != "" {
		t.Fatal("missing home event", d)
	}
	w.tick()
	if got := pushWatchData(t, p); got.Seq != d.Seq {
		t.Fatal("repeated home event", got)
	}
}

func checkPushWatchJoin(t *testing.T) {
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	_, _ = addPushDevice(t, p, "https://one.ts.net", "a")
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-r.Context().Done()
		close(canceled)
		<-release
		return nil, r.Context().Err()
	})
	cancel, done := w.start()
	w.next()
	pushWatchAnswer(t, w.ctx, w.home, "pending")
	w.commit(w.project)
	w.proceed()
	w.sent(entered)
	cancel()
	waitPushSignal(t, w.ctx, canceled)
	select {
	case <-done:
		t.Fatal("watch returned before the send joined")
	default:
	}
	close(release)
	select {
	case err := <-done:
		designOK(t, err)
	case <-w.ctx.Done():
		t.Fatal(w.ctx.Err())
	}
}

type noticeLockSignal struct {
	sync.Locker
	entered chan struct{}
}

func (l *noticeLockSignal) Lock() {
	select {
	case l.entered <- struct{}{}:
	default:
	}
	l.Locker.Lock()
}

func checkPushWatchRegistration(t *testing.T) {
	p := newPushStore(t.TempDir())
	w := newPushWatchCase(t, p)
	lock := &noticeLockSignal{Locker: w.control.noticeMu, entered: make(chan struct{}, 2)}
	w.control.noticeMu = lock
	addPushGeneral(t, p)
	pushWatchAnswer(t, w.ctx, w.home, "old")
	h := uiHandlerControl(w.home, w.project, "127.0.0.1:1234", "", w.control.signals, w.control)
	before := pushWatchData(t, p)
	bad := pushAPIRequest(h, "POST", "/settings/push/subscribe", "one.ts.net", `{"endpoint":"https://invalid.example/x"}`, nil)
	if bad.Code != 400 || !reflect.DeepEqual(before, pushWatchData(t, p)) {
		t.Fatal("invalid endpoint changed baseline", bad.Code)
	}
	checkPushAPIMessage(t, bad, lang.Current(), "알림 전송 주소가 올바르지 않습니다")
	select {
	case <-lock.entered:
	default:
		t.Fatalf("completed invalid endpoint request skipped notice lock: %d %s", bad.Code, bad.Body)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	p.write = func(path string, value any) error {
		if _, ok := value.(pushData); ok {
			once.Do(func() {
				close(entered)
				select {
				case <-release:
				case <-w.ctx.Done():
				}
			})
		}
		return pushWrite(path, value)
	}
	sent := make(chan struct{}, 1)
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		sent <- struct{}{}
		return &http.Response{StatusCode: 201, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	response := make(chan *http.Response, 1)
	requestDone := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer func() { unblock(); <-requestDone }()
	go func() {
		defer close(requestDone)
		r := pushAPIRequest(h, "POST", "/settings/push/subscribe", "one.ts.net", `{"endpoint":"https://fcm.googleapis.com/a"}`, nil)
		response <- r.Result()
	}()
	await := func(signal <-chan struct{}) {
		select {
		case <-signal:
		case result := <-response:
			defer result.Body.Close()
			body, err := io.ReadAll(result.Body)
			t.Fatalf("registration completed before entry: %d %s (%v)", result.StatusCode, body, err)
		case <-w.ctx.Done():
			t.Fatal(w.ctx.Err())
		}
	}
	await(entered)
	await(lock.entered)
	cancel, done := w.start()
	defer func() { unblock(); w.stop(cancel, done) }()
	await(lock.entered)
	pushWatchAnswer(t, w.ctx, w.home, "after scan")
	unblock()
	var result *http.Response
	select {
	case result = <-response:
	case <-w.ctx.Done():
		t.Fatal(w.ctx.Err())
	}
	defer result.Body.Close()
	var sub struct {
		Device string `json:"device"`
		After  int64  `json:"after"`
	}
	designOK(t, json.NewDecoder(result.Body).Decode(&sub))
	if result.StatusCode != 200 || sub.Device == "" || sub.After != 1 {
		t.Fatal(result.StatusCode, sub)
	}
	w.next()
	w.tick()
	w.proceed()
	w.sent(sent)
	w.tickIdle()
	d := pushWatchData(t, p)
	if len(d.Journal) != 2 || d.Journal[1].Body != "after scan" {
		t.Fatal("registration lost or backfilled a notice", d)
	}
}
