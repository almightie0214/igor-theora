package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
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
	t.Run("registration race", checkPushWatchRegistration)
	t.Run("watch shutdown", checkPushWatchJoin)
	t.Run("home signal", checkPushWatchHome)
}

func pushWatchControl(w *telegramWatchCase, p *pushStore) *consoleControl {
	c := newConsoleControl(w.ctx, w.bot.project, "", w.bot.signals)
	c.telegram, c.push = w.bot, p
	c.engineState = func(context.Context, string) (consoleRow, error) { return consoleRow{}, nil }
	return c
}

func startPushWatch(w *telegramWatchCase, c *consoleControl, observed ...chan struct{}) (context.CancelFunc, <-chan error) {
	ctx, cancel := context.WithCancel(w.ctx)
	w.bot.noticeTicks = w.ticks
	var events []telegramWatchEvent
	w.bot.noticeObserved = func(project, event string) {
		if event == "version" && len(observed) != 0 {
			select {
			case observed[0] <- struct{}{}:
			default:
			}
		}
		if event != "idle" {
			events = append(events, telegramWatchEvent{project, event})
			return
		}
		select {
		case w.rounds <- events:
			events = nil
		case <-ctx.Done():
		}
	}
	done := make(chan error, 1)
	go func() { done <- c.watchNotices(ctx, c.push) }()
	return cancel, done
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
	w := newTelegramWatchCase(t, false)
	p := newPushStore(t.TempDir())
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
	c := pushWatchControl(w, p)
	cancel, done := startPushWatch(w, c)
	defer func() { cancel(); designOK(t, telegramWait(t, w.ctx, done, "push watcher shutdown")) }()
	w.next()
	if d := pushWatchData(t, p); d.Seq != 0 {
		t.Fatal("history was not baselined", d)
	}
	pushWatchAnswer(t, w.ctx, w.other, "new")
	w.commit(w.b)
	w.next()
	waitPushSignal(t, w.ctx, sent)
	d := pushWatchData(t, p)
	if len(d.Journal) != 1 || d.Journal[0].Body != "new" || d.Journal[0].Project == "" {
		t.Fatal(d)
	}
	w.commit(w.b)
	w.next()
	if got := pushWatchData(t, p); got.Seq != d.Seq {
		t.Fatal("duplicate commit created notice", got)
	}
	fail.Store(true)
	pushWatchAnswer(t, w.ctx, w.other, "retry")
	w.commit(w.b)
	w.next()
	if got := pushWatchData(t, p); got.Seq != d.Seq {
		t.Fatal("failed record advanced", got)
	}
	fail.Store(false)
	w.commit(w.bot.project)
	w.next()
	waitPushSignal(t, w.ctx, sent)
	if got := pushWatchData(t, p); got.Seq != d.Seq+1 || got.Journal[1].Body != "retry" {
		t.Fatal("failed source was not retried", got)
	}
	pushWatchAnswer(t, w.ctx, w.third, "safety")
	w.tick()
	waitPushSignal(t, w.ctx, sent)
	if got := pushWatchData(t, p); got.Journal[len(got.Journal)-1].Body != "safety" {
		t.Fatal("safety tick missed change", got)
	}
	entries := []projectEntry{{Name: "A", Path: w.bot.project}, {Name: "B", Path: w.b}}
	writeConsoleSourceRegistry(t, w.homeDir, entries)
	w.bot.signals.change(w.c, []string{"projects"})
	w.expect(w.next(), "close", w.c)
	before := pushWatchData(t, p).Seq
	pushWatchAnswer(t, w.ctx, w.third, "readded")
	w.commit(w.c)
	w.tick()
	if got := pushWatchData(t, p); got.Seq != before {
		t.Fatal("removed source was inspected", got)
	}
	writeConsoleSourceRegistry(t, w.homeDir, append(entries, projectEntry{Name: "C", Path: w.c}))
	w.bot.signals.change(w.c, []string{"projects"})
	w.next()
	waitPushSignal(t, w.ctx, sent)
	if got := pushWatchData(t, p); got.Seq != before+1 || got.Journal[len(got.Journal)-1].Body != "readded" {
		t.Fatal("readded source lost a new event", got)
	}
}

func checkPushWatchHome(t *testing.T) {
	w := newTelegramWatchCase(t, false)
	p := newPushStore(t.TempDir())
	_, _ = addPushDevice(t, p, "https://one.ts.net", "a")
	sent := make(chan struct{}, 2)
	p.transport = pushTestTransport(func(*http.Request) (*http.Response, error) {
		sent <- struct{}{}
		return &http.Response{StatusCode: 201, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	var failing atomic.Bool
	c := pushWatchControl(w, p)
	c.engineState = func(context.Context, string) (consoleRow, error) {
		if failing.Load() {
			return consoleRow{"restart_failing": &parentRestartFailing{At: "start", Count: 3}}, nil
		}
		return consoleRow{}, nil
	}
	cancel, done := startPushWatch(w, c)
	defer func() { cancel(); designOK(t, telegramWait(t, w.ctx, done, "home watcher shutdown")) }()
	w.next()
	failing.Store(true)
	w.bot.signals.engineChanged(w.bot.project)
	w.next()
	waitPushSignal(t, w.ctx, sent)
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
	w := newTelegramWatchCase(t, false)
	p := newPushStore(t.TempDir())
	_, _ = addPushDevice(t, p, "https://one.ts.net", "a")
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	p.transport = pushTestTransport(func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-r.Context().Done()
		close(canceled)
		<-release
		return nil, r.Context().Err()
	})
	cancel, done := startPushWatch(w, pushWatchControl(w, p))
	w.next()
	pushWatchAnswer(t, w.ctx, w.home, "pending")
	w.commit(w.bot.project)
	w.next()
	waitPushSignal(t, w.ctx, entered)
	cancel()
	waitPushSignal(t, w.ctx, canceled)
	select {
	case <-done:
		t.Fatal("watch returned before the send joined")
	default:
	}
	close(release)
	designOK(t, telegramWait(t, w.ctx, done, "watch send joined"))
}

func checkPushWatchRegistration(t *testing.T) {
	w := newTelegramWatchCase(t, false)
	p := newPushStore(t.TempDir())
	addPushGeneral(t, p)
	c := pushWatchControl(w, p)
	pushWatchAnswer(t, w.ctx, w.home, "old")
	h := http.HandlerFunc(c.pushWrite)
	before := pushWatchData(t, p)
	bad := pushAPIRequest(h, "POST", "/settings/push/subscribe", "one.ts.net", `{"endpoint":"https://invalid.example/x"}`, nil)
	if bad.Code != 400 || !reflect.DeepEqual(before, pushWatchData(t, p)) {
		t.Fatal("invalid endpoint changed baseline", bad.Code)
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
	go func() {
		r := pushAPIRequest(h, "POST", "/settings/push/subscribe", "one.ts.net", `{"endpoint":"https://fcm.googleapis.com/a"}`, nil)
		response <- r.Result()
	}()
	waitPushSignal(t, w.ctx, entered)
	observed := make(chan struct{}, 1)
	cancel, done := startPushWatch(w, c, observed)
	waitPushSignal(t, w.ctx, observed)
	defer func() { cancel(); designOK(t, telegramWait(t, w.ctx, done, "registration watcher shutdown")) }()
	pushWatchAnswer(t, w.ctx, w.home, "after scan")
	close(release)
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
	waitPushSignal(t, w.ctx, sent)
	d := pushWatchData(t, p)
	if len(d.Journal) != 2 || d.Journal[1].Body != "after scan" {
		t.Fatal("registration lost or backfilled a notice", d)
	}
}
