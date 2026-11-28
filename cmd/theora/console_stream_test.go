package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

type streamRecord struct{ *httptest.ResponseRecorder }

func (streamRecord) SetWriteDeadline(time.Time) error { return nil }

type streamTestWriter struct {
	*httptest.ResponseRecorder
	phase                                   string
	entered, release, interrupt, cancelHold chan struct{}
	mu                                      sync.Mutex
	deadline                                time.Time
	deadlines                               int
	blocked                                 bool
	target                                  string
	writeErr, flushErr, deadlineErr         error
	interrupted                             sync.Once
}

func newStreamTestWriter(phase string) *streamTestWriter {
	return &streamTestWriter{ResponseRecorder: httptest.NewRecorder(), phase: phase,
		entered: make(chan struct{}), release: make(chan struct{}), interrupt: make(chan struct{})}
}

func (w *streamTestWriter) SetWriteDeadline(at time.Time) error {
	w.mu.Lock()
	w.deadline, w.deadlines = at, w.deadlines+1
	err := w.deadlineErr
	w.mu.Unlock()
	if !at.IsZero() && !at.After(time.Now()) {
		w.interrupted.Do(func() { close(w.interrupt) })
		if w.cancelHold != nil {
			<-w.cancelHold
		}
	}
	return err
}

func (w *streamTestWriter) wait(phase string) error {
	if phase != w.phase || w.blocked {
		return nil
	}
	w.blocked = true
	w.mu.Lock()
	at := w.deadline
	w.mu.Unlock()
	var timeout <-chan time.Time
	if !at.IsZero() {
		timer := time.NewTimer(time.Until(at))
		defer timer.Stop()
		timeout = timer.C
	}
	close(w.entered)
	select {
	case <-w.release:
		return nil
	case <-w.interrupt:
		return context.Canceled
	case <-timeout:
		return context.DeadlineExceeded
	}
}

func (w *streamTestWriter) Write(data []byte) (int, error) {
	if w.target == "" || strings.Contains(string(data), w.target) {
		if err := w.wait("write"); err != nil {
			return 0, err
		}
	}
	if w.writeErr != nil {
		return 0, w.writeErr
	}
	return w.ResponseRecorder.Write(data)
}

func (w *streamTestWriter) FlushError() error {
	if w.target == "" || strings.Contains(w.Body.String(), w.target) {
		if err := w.wait("flush"); err != nil {
			return err
		}
	}
	if w.flushErr != nil {
		return w.flushErr
	}
	w.ResponseRecorder.Flush()
	return nil
}

func streamAdvanceBy(delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	<-timer.C
	synctest.Wait()
}

func streamRequest(ctx context.Context, path string) *http.Request {
	r := httptest.NewRequest("GET", path, nil).WithContext(ctx)
	r.Host = "localhost:1234"
	return r
}

func streamFixture(t *testing.T, kind string) (*consoleSignals, http.Handler, string, func()) {
	project, s, c, h := writeConsole(t)
	if kind == "screen" {
		return c.signals, h, "/events", func() { c.signals.screenChange(consoleProjectSources(project).Sources[0].ID, []string{"tasks"}) }
	}
	path, finish := seedDesignStream(t, s)
	return c.signals, h, path, func() { finish(); c.signals.change(project, []string{"design_turns"}) }
}

func seedDesignStream(t *testing.T, s *store.Store) (string, func()) {
	t.Helper()
	ctx, at := t.Context(), time.Now()
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "stream"}, at)
	designOK(t, err)
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	_, err = s.ClaimDesignQueue(ctx, chat, turn, 0, run, at)
	designOK(t, err)
	designOK(t, s.AppendEvent(ctx, run, "note", `{"design_stream":{"request":1,"attempt":1,"item":0,"kind":"reply","op":"append","text":"preview"}}`, at))
	path := fmt.Sprintf("/api/design/stream/%d?turn=%d&run=%d", chat, turn, run)
	finish := func() {
		if err := s.AnswerDesignTurn(ctx, turn, run, "stored answer", store.DesignTurnMeta{}, at); err != nil {
			t.Error(err)
		}
	}
	return path, finish
}

func caseScreenGzipFlush(t *testing.T) {
	_, s, _, handler := writeConsole(t)
	seedTask(t, s)
	returned := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(returned)
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	transport := &http.Transport{DisableCompression: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/events", nil)
	designOK(t, err)
	req.Host = "localhost:1234"
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := client.Do(req)
	designOK(t, err)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Encoding") != "gzip" || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(resp.StatusCode, resp.Header)
	}
	reader, err := gzip.NewReader(resp.Body)
	designOK(t, err)
	defer reader.Close()
	lines := bufio.NewReader(reader)
	event, err := lines.ReadString('\n')
	designOK(t, err)
	data, err := lines.ReadString('\n')
	designOK(t, err)
	end, err := lines.ReadString('\n')
	designOK(t, err)
	if event != "event: base\n" || !strings.HasPrefix(data, "data: ") || end != "\n" {
		t.Fatal("incomplete compressed base", event, data, end)
	}
	var base struct {
		Sources []struct {
			Snapshot struct{ Tasks []consoleRow }
		}
	}
	designOK(t, json.Unmarshal([]byte(strings.TrimPrefix(data, "data: ")), &base))
	if len(base.Sources) != 1 || len(base.Sources[0].Snapshot.Tasks) != 1 || base.Sources[0].Snapshot.Tasks[0]["id"] != "T-1" {
		t.Fatal("base Task missing", data)
	}
	select {
	case <-returned:
		t.Fatal("base only arrived after handler ended")
	default:
	}
	cancel()
	awaitSignal(t, returned)
}

func caseScreenSendLife(t *testing.T) { checkStreamSendLife(t, "screen") }
func caseDesignSendLife(t *testing.T) { checkStreamSendLife(t, "design") }

func checkStreamSendLife(t *testing.T, kind string) {
	for _, phase := range []string{"write", "flush"} {
		for _, outcome := range []string{"slow", "cancel", "UI", "io"} {
			t.Run(phase+"/"+outcome, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					signals, h, path, finish := streamFixture(t, kind)
					checkStreamSend(t, kind, phase, outcome, signals, h, path, finish)
				})
			})
		}
	}
	t.Run("start", func(t *testing.T) { checkStreamStart(t, kind) })
	t.Run("keepalive", func(t *testing.T) { checkStreamKeepalive(t, kind) })
	for _, end := range []string{"UI", "request"} {
		t.Run("idle/"+end, func(t *testing.T) { checkStreamIdleCancel(t, kind, end) })
	}
	if kind == "design" {
		t.Run("terminal", checkStreamTerminal)
		t.Run("peer", checkDesignStreamPeer)
	}
}

func checkStreamSend(t *testing.T, kind, phase, outcome string, signals *consoleSignals, h http.Handler, path string, finish func()) {
	uiCtx, stopUI := context.WithCancel(signals.ctx)
	defer stopUI()
	signals.ctx = uiCtx // No stream has started using this test fixture yet.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := newStreamTestWriter(phase)
	w.cancelHold = make(chan struct{})
	if outcome == "io" {
		if phase == "write" {
			w.writeErr = errors.New("write failed")
		} else {
			w.flushErr = errors.New("flush failed")
		}
	}
	returned := make(chan struct{})
	go func() { h.ServeHTTP(w, streamRequest(ctx, path)); close(returned) }()
	<-w.entered
	if outcome == "cancel" || outcome == "UI" {
		if outcome == "UI" {
			stopUI()
		} else {
			cancel()
		}
		<-w.interrupt
		synctest.Wait()
		screenStillWaiting(t, returned)
		close(w.cancelHold)
	} else {
		streamAdvanceBy(6 * time.Second)
		screenStillWaiting(t, returned)
		close(w.release)
		synctest.Wait()
		if outcome == "slow" {
			checkStreamFrame(t, w, kind)
			if kind == "design" {
				finish()
			} else {
				cancel()
				<-w.interrupt
			}
			close(w.cancelHold)
		}
	}
	<-returned
	checkStreamNoSubscribers(t, signals)
	w.mu.Lock()
	before := w.deadlines
	w.mu.Unlock()
	cancel()
	stopUI()
	synctest.Wait()
	if w.deadlines != before {
		t.Error("callback touched writer after handler returned")
	}
	if kind == "design" && outcome == "slow" && !strings.Contains(w.Body.String(), "event: terminal\n") {
		t.Error("normal end lost terminal", w.Body.String())
	}
}

func checkStreamIdleCancel(t *testing.T, kind, end string) {
	synctest.Test(t, func(t *testing.T) {
		signals, h, path, _ := streamFixture(t, kind)
		ui, stopUI := context.WithCancel(signals.ctx)
		defer stopUI()
		signals.ctx = ui
		request, stopRequest := context.WithCancel(t.Context())
		defer stopRequest()
		w := newStreamTestWriter("")
		returned := make(chan struct{})
		go func() { h.ServeHTTP(w, streamRequest(request, path)); close(returned) }()
		synctest.Wait()
		checkStreamFrame(t, w, kind)
		screenStillWaiting(t, returned)
		if end == "UI" {
			stopUI()
		} else {
			stopRequest()
		}
		synctest.Wait()
		select {
		case <-returned:
			checkStreamNoSubscribers(t, signals)
		default:
			t.Error("idle stream did not end on", end, "cancellation")
			stopUI()
			stopRequest()
			<-returned
		}
	})
}

func checkStreamFrame(t *testing.T, w *streamTestWriter, kind string) {
	want := "event: base\ndata: "
	if kind == "design" {
		want = "id: 1\nevent: snapshot\ndata: "
	}
	frame := strings.SplitN(w.Body.String(), "data: ", 2)
	valid := len(frame) == 2 && json.Valid([]byte(strings.SplitN(frame[1], "\n\n", 2)[0]))
	if !valid || !w.Flushed || !strings.HasPrefix(w.Body.String(), want) || !strings.HasSuffix(w.Body.String(), "\n\n") {
		t.Error("slow request lost complete frame", w.Flushed, w.Body.String())
	}
}

func checkStreamNoSubscribers(t *testing.T, signals *consoleSignals) {
	signals.mu.Lock()
	defer signals.mu.Unlock()
	if len(signals.screens) != 0 || len(signals.listeners) != 0 || len(signals.notices) != 0 {
		t.Error("stream subscriptions remain", len(signals.screens), len(signals.listeners), len(signals.notices))
	}
}

func checkStreamKeepalive(t *testing.T, kind string) {
	for _, phase := range []string{"write", "flush"} {
		t.Run(phase, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				signals, h, path, _ := streamFixture(t, kind)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				w := newStreamTestWriter(phase)
				w.target = ": keepalive"
				returned := make(chan struct{})
				go func() { h.ServeHTTP(w, streamRequest(ctx, path)); close(returned) }()
				synctest.Wait()
				streamAdvanceBy(31 * time.Second)
				<-w.entered
				streamAdvanceBy(6 * time.Second)
				screenStillWaiting(t, returned)
				close(w.release)
				synctest.Wait()
				if !strings.HasSuffix(w.Body.String(), ": keepalive\n\n") {
					t.Error("slow keepalive was truncated", w.Body.String())
				}
				cancel()
				<-returned
				checkStreamNoSubscribers(t, signals)
			})
		})
	}
}

func checkDesignStreamPeer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		signals, h, path, finish := streamFixture(t, "design")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		w, peer := newStreamTestWriter("write"), newStreamTestWriter("")
		returned, peerDone := make(chan struct{}), make(chan struct{})
		go func() { h.ServeHTTP(w, streamRequest(ctx, path)); close(returned) }()
		<-w.entered
		go func() { h.ServeHTTP(peer, streamRequest(t.Context(), path)); close(peerDone) }()
		synctest.Wait()
		checkStreamFrame(t, peer, "design")
		finish()
		<-peerDone
		screenStillWaiting(t, returned)
		if !strings.Contains(peer.Body.String(), "event: terminal\n") || !strings.Contains(peer.Body.String(), "stored answer") {
			t.Error("blocked connection prevented peer terminal", peer.Body.String())
		}
		cancel()
		<-returned
		checkStreamNoSubscribers(t, signals)
	})
}

func checkStreamTerminal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		signals, h, path, finish := streamFixture(t, "design")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		w := newStreamTestWriter("flush")
		w.target = "event: terminal"
		returned := make(chan struct{})
		go func() { h.ServeHTTP(w, streamRequest(ctx, path)); close(returned) }()
		synctest.Wait()
		finish()
		<-w.entered
		streamAdvanceBy(6 * time.Second)
		screenStillWaiting(t, returned)
		close(w.release)
		<-returned
		if !w.Flushed || !strings.Contains(w.Body.String(), "id: 1\nevent: terminal\n") || !strings.Contains(w.Body.String(), "stored answer") || !strings.HasSuffix(w.Body.String(), "\n\n") {
			t.Error("slow terminal lost stored answer/cursor", w.Body.String())
		}
		checkStreamNoSubscribers(t, signals)
		before := w.deadlines
		cancel()
		synctest.Wait()
		if before != w.deadlines {
			t.Error("terminal left cancellation callback")
		}
	})
}

func checkStreamStart(t *testing.T, kind string) {
	for _, input := range []string{"canceled", "unsupported", "deadline error"} {
		t.Run(input, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				signals, h, path, _ := streamFixture(t, kind)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				w := newStreamTestWriter("")
				var out http.ResponseWriter = w
				if input == "canceled" {
					cancel()
				} else if input == "unsupported" {
					out = w.ResponseRecorder
				} else {
					w.deadlineErr = errors.New("deadline failed")
				}
				h.ServeHTTP(out, streamRequest(ctx, path))
				if strings.Contains(w.Body.String(), "event:") || input != "canceled" && w.Code != 500 {
					t.Error("invalid stream start", w.Code, w.Body.String())
				}
				checkStreamNoSubscribers(t, signals)
				before := w.deadlines
				cancel()
				synctest.Wait()
				if w.deadlines != before {
					t.Error("failed start left cancellation callback")
				}
			})
		})
	}
}
