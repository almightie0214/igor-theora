package main

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/store"
)

func caseScreenBaseCancel(t *testing.T) {
	for _, phase := range []string{"load", "read queue", "publication"} {
		t.Run(phase, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { checkScreenBaseCancel(t, phase) })
		})
	}
	t.Run("read failure", checkScreenReadError)
	t.Run("stream read queue", checkScreenStreamQueueCancel)
	t.Run("stream peer", checkScreenStreamPeer)
	t.Run("stream failure", checkScreenStreamFailure)
}

func checkScreenReadError(t *testing.T) {
	signals := newConsoleSignals(t.Context())
	definition := consoleProjectSource{ID: "project"}
	src := screenTestSource(t, signals, consoleProjects{}, definition)
	live := newScreenFeed()
	initial := screenView{seq: 10, data: consoleRow{"counts": 1}}
	src.load = func(context.Context, screenView, []string) (screenView, error) { return initial, nil }
	_, err := src.base(t.Context(), live)
	designOK(t, err)
	peer := screenTestSource(t, signals, consoleProjects{}, definition)
	readErr := errors.New("store read failed")
	src.load = func(context.Context, screenView, []string) (screenView, error) {
		return screenView{seq: 99, data: consoleRow{"counts": 99}}, readErr
	}
	feed := newScreenFeed()
	base, err := peer.base(t.Context(), feed)
	if base != nil || !errors.Is(err, readErr) || !src.failed || !reflect.DeepEqual(src.last, initial) {
		t.Error("read failure did not preserve source failure boundary", base, err, src.failed, src.last)
	}
	if messages, failed := live.take(); !failed || len(messages) != 0 {
		t.Error("read failure did not close existing subscriber", messages, failed)
	}
	if len(src.feeds) != 1 {
		t.Error("failed base registered a feed")
	}
	signals.screenRemove([]*screenSource{peer}, feed)
	signals.screenRemove([]*screenSource{src}, live)
	checkScreenClosed(t, signals, src)
}

func screenTestSource(t *testing.T, signals *consoleSignals, registry consoleProjects, source consoleProjectSource) *screenSource {
	src, err := signals.screenSource(t.Context(), registry, source)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func checkScreenBaseCancel(t *testing.T, phase string) {
	signals := newConsoleSignals(t.Context())
	definition := consoleProjectSource{ID: "project"}
	src := screenTestSource(t, signals, consoleProjects{}, definition)
	live := newScreenFeed()
	src.load = func(context.Context, screenView, []string) (screenView, error) {
		return screenView{seq: 10, data: consoleRow{"counts": 1}}, nil
	}
	_, err := src.base(t.Context(), live)
	designOK(t, err)
	peer := screenTestSource(t, signals, consoleProjects{}, definition)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	calls := 0
	src.load = func(ctx context.Context, last screenView, tables []string) (screenView, error) {
		calls++
		close(entered)
		if tables != nil {
			<-release
			if ctx.Err() != nil {
				t.Error("base request canceled shared work", ctx.Err())
			}
			return last, nil
		}
		if phase == "publication" {
			cancel()
		} else {
			<-ctx.Done()
			<-release
		}
		return screenView{seq: 99, data: consoleRow{"counts": 99}}, nil
	}
	if phase == "read queue" {
		src.notice([]string{"tasks"})
		<-entered
	}
	feed := newScreenFeed()
	result := make(chan error, 1)
	go func() {
		base, err := peer.base(ctx, feed)
		if base != nil {
			t.Error("canceled base published partial data", base)
		}
		signals.screenRemove([]*screenSource{peer}, feed)
		result <- err
	}()
	synctest.Wait()
	if phase == "load" {
		<-entered
		cancel()
		synctest.Wait()
		if len(result) != 0 {
			t.Error("base returned before its load ended")
		}
		close(release)
	} else if phase == "read queue" {
		cancel()
	}
	synctest.Wait()
	checkScreenBaseResult(t, result)
	if phase == "read queue" {
		checkScreenQueuedRead(t, calls, release, live)
	}
	checkScreenPeerActive(t, signals, src, feed, live)
	signals.screenRemove([]*screenSource{src}, live)
	checkScreenClosed(t, signals, src)
}

func checkScreenBaseResult(t *testing.T, result <-chan error) {
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Error("base cancellation", err)
		}
	default:
		t.Error("request cancellation did not release base")
	}
}

func checkScreenQueuedRead(t *testing.T, calls int, release chan struct{}, live *screenFeed) {
	if calls != 1 {
		t.Error("waiting base started another load", calls)
	}
	close(release)
	synctest.Wait()
	messages, failed := live.take()
	if failed || len(messages) != 1 || messages[0].event != "tables" {
		t.Error("shared read did not finish after base cancellation", messages, failed)
	}
}

func checkScreenPeerActive(t *testing.T, signals *consoleSignals, src *screenSource, feed, live *screenFeed) {
	if src.failed || src.last.seq != 10 || src.last.data["counts"] != 1 || src.refs != 1 || len(src.feeds) != 1 {
		t.Error("canceled base changed shared source", src.failed, src.last, src.refs, len(src.feeds))
	}
	for _, f := range []*screenFeed{feed, live} {
		if messages, failed := f.take(); len(messages) != 0 || failed {
			t.Error("canceled base disturbed a feed", messages, failed)
		}
	}
	src.load = func(context.Context, screenView, []string) (screenView, error) {
		return screenView{seq: 11, data: consoleRow{"counts": 2}}, nil
	}
	signals.screenChange(src.source.ID, []string{"tasks"})
	synctest.Wait()
	messages, failed := live.take()
	if failed || len(messages) != 2 || messages[0].event != "rows" || messages[0].data.(consoleRow)["counts"] != 2 || messages[1].event != "tables" || src.last.seq != 11 {
		t.Error("remaining subscriber stopped updating", messages, failed, src.last)
	}
}

func screenStillWaiting(t *testing.T, result <-chan struct{}) {
	select {
	case <-result:
		t.Error("returned before source cleanup")
	default:
	}
}

func checkScreenClosed(t *testing.T, signals *consoleSignals, sources ...*screenSource) {
	signals.mu.Lock()
	defer signals.mu.Unlock()
	if len(signals.screens) != 0 || len(signals.listeners) != 0 {
		t.Error("screen subscriptions remain", len(signals.screens), len(signals.listeners))
	}
	for _, src := range sources {
		src.mu.Lock()
		if src.refs != 0 || len(src.feeds) != 0 || src.busy || len(src.pending) != 0 || len(src.read) != 0 || !src.closing || src.ctx.Err() == nil {
			t.Error("source cleanup incomplete", src.refs, len(src.feeds), src.busy, src.pending, len(src.read), src.closing, src.ctx.Err())
		}
		src.mu.Unlock()
		select {
		case <-src.done:
		default:
			t.Error("source cleanup not joined")
		}
	}
}

func caseScreenSourceClosing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		signals := newConsoleSignals(t.Context())
		definition := consoleProjectSource{ID: "project"}
		src := screenTestSource(t, signals, consoleProjects{}, definition)
		entered, release := make(chan struct{}), make(chan struct{})
		loads := 0
		src.load = func(ctx context.Context, _ screenView, _ []string) (screenView, error) {
			loads++
			close(entered)
			<-ctx.Done()
			<-release
			return screenView{}, ctx.Err()
		}
		signals.screenChange(definition.ID, []string{"tasks"})
		<-entered
		removed, noticed := make(chan struct{}), make(chan struct{})
		start, ready := make(chan struct{}), make(chan struct{}, 2)
		go func() {
			ready <- struct{}{}
			<-start
			signals.screenRemove([]*screenSource{src}, nil)
			close(removed)
		}()
		go func() {
			ready <- struct{}{}
			<-start
			src.notice([]string{"goals"})
			close(noticed)
		}()
		<-ready
		<-ready
		close(start)
		<-noticed
		synctest.Wait()
		screenStillWaiting(t, removed)
		// Both the hub entry and the direct source admission can race with the last release.
		signals.screenChange(definition.ID, []string{"goals"})
		src.notice([]string{"events"})
		ctx, cancel := context.WithCancel(t.Context())
		canceled := make(chan error, 1)
		go func() {
			next, err := signals.screenSource(ctx, consoleProjects{}, definition)
			if next != nil {
				t.Error("closing source accepted canceled subscriber")
				signals.screenRemove([]*screenSource{next}, nil)
			}
			canceled <- err
		}()
		acquired := make(chan *screenSource, 1)
		go func() {
			next, err := signals.screenSource(t.Context(), consoleProjects{}, definition)
			if err != nil {
				t.Error(err)
			}
			acquired <- next
		}()
		synctest.Wait()
		if len(acquired) != 0 || len(canceled) != 0 {
			t.Error("new subscriber did not wait for source cleanup")
		}
		cancel()
		synctest.Wait()
		if err := <-canceled; !errors.Is(err, context.Canceled) {
			t.Error("waiting subscriber cancellation", err)
		}
		if src.refs != 0 || len(src.pending) != 0 || loads != 1 {
			t.Error("closing source accepted new work", src.refs, src.pending, loads)
		}
		close(release)
		<-removed
		checkScreenNewSource(t, signals, src, <-acquired)
	})
}

func checkScreenNewSource(t *testing.T, signals *consoleSignals, old, next *screenSource) {
	if next == old || next == nil {
		t.Fatal("subscriber reused closing source")
	}
	if signals.screens[old.source.ID] != next || next.refs != 1 {
		t.Error("old cleanup removed new source")
	}
	next.load = func(context.Context, screenView, []string) (screenView, error) {
		return screenView{seq: 20, data: consoleRow{"counts": 2}}, nil
	}
	feed := newScreenFeed()
	base, err := next.base(t.Context(), feed)
	if err != nil || base["after"] != int64(20) || base["snapshot"].(consoleRow)["counts"] != 2 {
		t.Error("new source cannot read a fresh base", base, err)
	}
	signals.screenRemove([]*screenSource{next}, feed)
	checkScreenClosed(t, signals, old, next)
}

func screenRepoOnly(tables []string) bool { return len(tables) == 1 && tables[0] == "repo" }

func caseScreenSourcesCancel(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	other, _ := projectStore(t)
	writeConsoleSourceRegistry(t, projectHome(t), []projectEntry{{Path: other}})
	registry := consoleProjectSources(project)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		signals := newConsoleSignals(t.Context())
		c := newConsoleControl(t.Context(), project, "", signals)
		sources := []*screenSource{}
		entered, release := make(chan struct{}, 2), make(chan struct{})
		for _, definition := range registry.Sources {
			src := screenTestSource(t, signals, registry, definition)
			src.load = func(ctx context.Context, last screenView, tables []string) (screenView, error) {
				if screenRepoOnly(tables) {
					return last, nil
				}
				if tables == nil {
					return screenView{data: consoleRow{"counts": 1}}, nil
				}
				entered <- struct{}{}
				<-ctx.Done()
				<-release
				return screenView{}, ctx.Err()
			}
			sources = append(sources, src)
		}
		returned := make(chan struct{})
		h := c.handler(uiHandlerControl(s, project, "127.0.0.1:1234", "", signals, c))
		out := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/events?project="+sources[0].source.ID+","+sources[1].source.ID, nil).WithContext(ctx)
		r.Host = "127.0.0.1:1234"
		go func() { h.ServeHTTP(streamRecord{out}, r); close(returned) }()
		synctest.Wait()
		for _, src := range sources {
			src.notice([]string{"tasks"})
			<-entered
		}
		signals.screenRemove(sources, nil)
		cancel()
		joined := make(chan struct{})
		go func() { c.joinWork(); close(joined) }()
		synctest.Wait()
		for _, src := range sources {
			if src.ctx.Err() == nil || src.refs != 0 {
				t.Error("handler join delayed another source cancellation", src.source.ID)
			}
		}
		screenStillWaiting(t, returned)
		screenStillWaiting(t, joined)
		close(release)
		<-returned
		<-joined
		checkScreenClosed(t, signals, sources...)
	})
}

// These are load-owned barriers around a real temporary read-only Store, not Store.Close hooks.
type screenReadGate struct {
	entered, canceled, allowClose, closed, allowReturn chan struct{}
}

func newScreenReadGate() *screenReadGate {
	return &screenReadGate{make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})}
}

func (g *screenReadGate) load(t *testing.T, src *screenSource, ctx context.Context) (screenView, error) {
	s, err := src.registry.open(src.source.ID)
	var seq int64
	if err == nil {
		seq, err = s.ScreenLastSeq(ctx)
	}
	if err != nil {
		t.Error(err)
	}
	close(g.entered)
	<-ctx.Done()
	close(g.canceled)
	<-g.allowClose
	if s != nil {
		err = errors.Join(err, s.Close())
		if _, readErr := s.ScreenLastSeq(context.WithoutCancel(ctx)); readErr == nil {
			t.Error("read-only Store remained open after Close")
		}
	}
	close(g.closed)
	<-g.allowReturn
	return screenView{seq: seq + 100, data: consoleRow{"counts": 100}}, err
}

func checkUIScreenSourceJoin(t *testing.T, project string, s *store.Store, phase, cancellation string) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stopUI := context.WithCancel(t.Context())
		defer stopUI()
		requestCtx, stopRequest := context.WithCancel(t.Context())
		defer stopRequest()
		signals := newConsoleSignals(ctx)
		c := newConsoleControl(ctx, project, "", signals)
		registry := consoleProjectSources(project)
		src := screenTestSource(t, signals, registry, registry.Sources[0])
		gate := newScreenReadGate()
		initial := screenView{seq: 10, data: consoleRow{"counts": 1}}
		src.load = func(ctx context.Context, last screenView, tables []string) (screenView, error) {
			if screenRepoOnly(tables) {
				return last, nil
			}
			if phase == "work" && tables == nil {
				return initial, nil
			}
			return gate.load(t, src, ctx)
		}
		out := httptest.NewRecorder()
		request := httptest.NewRequest("GET", "/events", nil).WithContext(requestCtx)
		request.Host = "127.0.0.1:1234"
		returned := make(chan struct{})
		h := c.handler(uiHandlerControl(s, project, "127.0.0.1:1234", "", signals, c))
		go func() { h.ServeHTTP(streamRecord{out}, request); close(returned) }()
		if phase == "work" {
			synctest.Wait()
			if out.Body.Len() == 0 {
				t.Error("initial base not sent")
			}
			signals.screenChange(src.source.ID, []string{"tasks"})
		}
		<-gate.entered
		signals.screenRemove([]*screenSource{src}, nil)
		joined := make(chan struct{})
		go func() { c.joinWork(); close(joined) }()
		synctest.Wait()
		screenStillWaiting(t, joined)
		if cancellation == "UI" {
			stopUI()
		} else {
			stopRequest()
		}
		<-gate.canceled
		synctest.Wait()
		screenStillWaiting(t, returned)
		screenStillWaiting(t, joined)
		if phase == "work" {
			signals.screenChange(src.source.ID, []string{"events"})
			src.notice([]string{"goals"})
		}
		close(gate.allowClose)
		<-gate.closed
		synctest.Wait()
		screenStillWaiting(t, returned)
		screenStillWaiting(t, joined)
		close(gate.allowReturn)
		<-returned
		<-joined
		if phase == "base" && (out.Body.Len() != 0 || src.last.data != nil || src.last.seq != 0) {
			t.Error("canceled first base was published", out.Body.String(), src.last)
		}
		if phase == "work" && !reflect.DeepEqual(src.last, initial) {
			t.Error("canceled worker advanced snapshot/cursor", src.last)
		}
		checkScreenClosed(t, signals, src)
	})
}

func checkScreenStreamFailure(t *testing.T) {
	project, _ := projectStore(t)
	for _, initial := range []bool{true, false} {
		t.Run(fmt.Sprint(initial), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				signals := newConsoleSignals(t.Context())
				registry := consoleProjectSources(project)
				src := screenTestSource(t, signals, registry, registry.Sources[0])
				src.load = func(_ context.Context, last screenView, tables []string) (screenView, error) {
					if screenRepoOnly(tables) {
						return last, nil
					}
					if !initial && tables == nil {
						return screenView{seq: 10, data: consoleRow{"counts": 1}}, nil
					}
					return screenView{}, errors.New("store read failed")
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				w := newStreamTestWriter("")
				returned := make(chan struct{})
				go func() { signals.projectStream(w, streamRequest(ctx, "/events"), project); close(returned) }()
				synctest.Wait()
				if !initial {
					src.notice([]string{"tasks"})
				}
				<-returned
				if initial && w.Body.String() != ": base read failed\n\n" {
					t.Error("base failure changed reconnect frame", w.Body.String())
				}
				signals.screenRemove([]*screenSource{src}, nil)
				checkScreenClosed(t, signals, src)
				before := w.deadlines
				cancel()
				synctest.Wait()
				if before != w.deadlines {
					t.Error("source failure left cancellation callback")
				}
			})
		})
	}
}

func checkScreenStreamQueueCancel(t *testing.T) {
	project, _ := projectStore(t)
	synctest.Test(t, func(t *testing.T) {
		signals := newConsoleSignals(t.Context())
		registry := consoleProjectSources(project)
		src := screenTestSource(t, signals, registry, registry.Sources[0])
		entered, release := make(chan struct{}), make(chan struct{})
		calls := 0
		src.load = func(ctx context.Context, _ screenView, _ []string) (screenView, error) {
			calls++
			close(entered)
			<-release
			if ctx.Err() != nil {
				t.Error("waiting stream canceled shared read", ctx.Err())
			}
			return screenView{seq: 10, data: consoleRow{"counts": 1}}, nil
		}
		src.notice([]string{"tasks"})
		<-entered
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		w := newStreamTestWriter("")
		returned := make(chan struct{})
		go func() { signals.projectStream(w, streamRequest(ctx, "/events"), project); close(returned) }()
		synctest.Wait()
		if src.refs != 2 {
			t.Error("stream did not enter shared base queue", src.refs)
		}
		cancel()
		<-returned
		if w.Body.Len() != 0 || calls != 1 || len(src.feeds) != 0 || src.refs != 1 || src.failed {
			t.Error("canceled queued stream read or published base", w.Body.String(), calls, src.refs, src.failed)
		}
		close(release)
		synctest.Wait()
		signals.screenRemove([]*screenSource{src}, nil)
		checkScreenClosed(t, signals, src)
	})
}

func checkScreenStreamPeer(t *testing.T) {
	project, _ := projectStore(t)
	synctest.Test(t, func(t *testing.T) {
		signals := newConsoleSignals(t.Context())
		registry := consoleProjectSources(project)
		src := screenTestSource(t, signals, registry, registry.Sources[0])
		entered, release := make(chan struct{}), make(chan struct{})
		src.load = func(ctx context.Context, last screenView, tables []string) (screenView, error) {
			if screenRepoOnly(tables) {
				return last, nil
			}
			if tables == nil {
				return screenView{seq: 10, data: consoleRow{"counts": 1}}, nil
			}
			close(entered)
			<-release
			if ctx.Err() != nil {
				t.Error("departed stream canceled peer read", ctx.Err())
			}
			return screenView{seq: 11, data: consoleRow{"counts": 2}}, nil
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		peerCtx, stopPeer := context.WithCancel(t.Context())
		defer stopPeer()
		w, peer := newStreamTestWriter("write"), newStreamTestWriter("")
		returned, peerDone := make(chan struct{}), make(chan struct{})
		go func() { signals.projectStream(w, streamRequest(ctx, "/events"), project); close(returned) }()
		<-w.entered
		go func() { signals.projectStream(peer, streamRequest(peerCtx, "/events"), project); close(peerDone) }()
		synctest.Wait()
		if !peer.Flushed {
			t.Error("blocked connection prevented peer base")
		}
		src.notice([]string{"tasks"})
		<-entered
		signals.screenRemove([]*screenSource{src}, nil)
		cancel()
		<-returned
		if src.ctx.Err() != nil || src.refs != 1 || len(src.feeds) != 1 {
			t.Error("departed stream closed shared source", src.ctx.Err(), src.refs, len(src.feeds))
		}
		close(release)
		synctest.Wait()
		if !strings.Contains(peer.Body.String(), "event: rows\ndata: {\"counts\":2,") || src.last.seq != 11 {
			t.Error("remaining stream lost next row/cursor", peer.Body.String(), src.last)
		}
		stopPeer()
		<-peerDone
		checkScreenClosed(t, signals, src)
	})
}

func checkUIScreenSendJoin(t *testing.T, project string, s *store.Store, phase, cancellation string) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stopUI := context.WithCancel(t.Context())
		defer stopUI()
		requestCtx, stopRequest := context.WithCancel(t.Context())
		defer stopRequest()
		signals := newConsoleSignals(ctx)
		c := newConsoleControl(ctx, project, "", signals)
		registry := consoleProjectSources(project)
		src := screenTestSource(t, signals, registry, registry.Sources[0])
		gate := newScreenReadGate()
		initial := screenView{seq: 10, data: consoleRow{"counts": 1}}
		src.load = func(ctx context.Context, last screenView, tables []string) (screenView, error) {
			if screenRepoOnly(tables) {
				return last, nil
			}
			if tables == nil {
				return initial, nil
			}
			return gate.load(t, src, ctx)
		}
		w := newStreamTestWriter(phase)
		w.cancelHold = make(chan struct{})
		returned := make(chan struct{})
		h := c.handler(uiHandlerControl(s, project, "localhost:1234", "", signals, c))
		go func() { h.ServeHTTP(w, streamRequest(requestCtx, "/events")); close(returned) }()
		<-w.entered
		src.notice([]string{"tasks"})
		<-gate.entered
		signals.screenRemove([]*screenSource{src}, nil)
		joined := make(chan struct{})
		go func() { c.joinWork(); close(joined) }()
		if cancellation == "UI" {
			stopUI()
		} else {
			stopRequest()
		}
		<-w.interrupt
		<-gate.canceled
		synctest.Wait()
		screenStillWaiting(t, returned)
		screenStillWaiting(t, joined)
		before := w.deadlines
		close(w.cancelHold)
		synctest.Wait()
		screenStillWaiting(t, returned)
		screenStillWaiting(t, joined)
		close(gate.allowClose)
		<-gate.closed
		synctest.Wait()
		screenStillWaiting(t, returned)
		screenStillWaiting(t, joined)
		close(gate.allowReturn)
		<-returned
		<-joined
		if !reflect.DeepEqual(src.last, initial) {
			t.Error("canceled send advanced source cursor", src.last)
		}
		stopUI()
		stopRequest()
		synctest.Wait()
		if before != w.deadlines {
			t.Error("callback touched writer after handler returned")
		}
		checkScreenClosed(t, signals, src)
	})
}
