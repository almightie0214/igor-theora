package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

type consoleSignals struct {
	mu        sync.Mutex
	listeners map[chan struct{}]uint8
	hub       *changeHub
	parent    *consoleSignals
	streams   map[*consoleSignals]map[string]bool
	screens   map[string]*screenSource
	notices   map[*consoleNotice]bool
}

// Notice subscribers consume committed table changes without building a screen.
// A buffered wake retains a change arriving while the subscriber is reading.
type consoleNotice struct {
	project string
	tables  []string
	wake    chan struct{}
}

func (s *consoleSignals) subscribeChanges(project string, tables []string) (<-chan struct{}, func(), error) {
	project, err := consoleProjectPath(project)
	if err != nil {
		return nil, nil, err
	}
	n := &consoleNotice{project, tables, make(chan struct{}, 1)}
	s.mu.Lock()
	if s.notices == nil {
		s.notices = map[*consoleNotice]bool{}
	}
	s.notices[n] = true
	s.mu.Unlock()
	return n.wake, func() { s.mu.Lock(); defer s.mu.Unlock(); delete(s.notices, n) }, nil
}

func (s *consoleSignals) notice(project string, tables []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for n := range s.notices {
		if n.project != project || !slices.ContainsFunc(tables, func(table string) bool { return slices.Contains(n.tables, table) }) {
			continue
		}
		select {
		case n.wake <- struct{}{}:
		default:
		}
	}
}

func newConsoleSignals() *consoleSignals {
	return &consoleSignals{listeners: map[chan struct{}]uint8{}, streams: make(map[*consoleSignals]map[string]bool)}
}

func (s *consoleSignals) publish(bits uint8) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.listeners {
		s.listeners[ch] |= bits
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (s *consoleSignals) publishSource(id string) {
	s.publish(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	for stream, sources := range s.streams {
		if sources[id] {
			stream.publish(1)
		}
	}
}

func (s *consoleSignals) subscribe() (chan struct{}, func() uint8, func()) {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	s.listeners[ch] = 1
	ch <- struct{}{}
	s.mu.Unlock()
	take := func() uint8 {
		s.mu.Lock()
		defer s.mu.Unlock()
		bits := s.listeners[ch]
		s.listeners[ch] = 0
		return bits
	}
	remove := func() { s.mu.Lock(); defer s.mu.Unlock(); delete(s.listeners, ch) }
	return ch, take, remove
}

func (s *consoleSignals) stream(w http.ResponseWriter, r *http.Request, feed *screenFeed, bases []consoleRow) {
	w.Header().Set("Content-Type", "text/event-stream")
	text, err := screenText([]screenMessage{{"base", consoleRow{"sources": bases}}})
	if err != nil || !consoleStreamWrite(w, text) {
		return
	}
	ch, take, remove := s.subscribe()
	defer remove()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		text := ""
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			text = ": keepalive\n\n"
		case <-feed.wake:
			messages, failed := feed.take()
			if failed {
				return
			}
			var err error
			text, err = screenText(messages)
			if err != nil {
				return
			}
		case <-ch:
			bits := take()
			if bits&2 != 0 {
				text += "event: engine\ndata:\n\n"
			}
			if bits&4 != 0 {
				text += "event: ui\ndata:\n\n"
			}
		}
		if !consoleStreamWrite(w, text) {
			return
		}
	}
}

func consoleStreamWrite(w http.ResponseWriter, text string) bool {
	control := http.NewResponseController(w)
	_ = control.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := fmt.Fprint(w, text); err != nil {
		return false
	}
	return control.Flush() == nil
}

func (s *consoleSignals) projectStream(w http.ResponseWriter, r *http.Request, project string) {
	request, id, explicit, err := consoleDetailRequest(r)
	if err != nil || request.URL.RawQuery != "" {
		consoleJSON(w, nil, consoleInvalid("invalid event project query"), http.StatusBadRequest)
		return
	}
	registry := consoleProjectSources(project)
	if !explicit {
		id = registry.Sources[0].ID
	}
	var sources []consoleProjectSource
	seen := make(map[string]bool)
	for id := range strings.SplitSeq(id, ",") {
		source, err := registry.resolve(id)
		if id == "" || err != nil || source.Error != "" {
			consoleJSON(w, nil, consoleInvalid("unknown or unreadable event project"), http.StatusBadRequest)
			return
		}
		if !seen[source.ID] {
			sources = append(sources, source)
			seen[source.ID] = true
		}
	}
	feed := newScreenFeed()
	bases := []consoleRow{}
	for _, source := range sources {
		src := s.screenSource(registry, source)
		defer s.screenRemove(src, feed)
		base, err := src.base(feed)
		if err != nil {
			// A closed SSE response lets EventSource retry a transient read failure.
			// An HTTP error here permanently stops its automatic reconnect.
			w.Header().Set("Content-Type", "text/event-stream")
			consoleStreamWrite(w, ": base read failed\n\n")
			return
		}
		bases = append(bases, base)
	}
	if len(sources) == 1 && sources[0].Current {
		s.stream(w, r, feed, bases)
		return
	}
	s.projectWatchStream(w, r, feed, bases, sources, seen)
}

func (s *consoleSignals) projectWatchStream(w http.ResponseWriter, r *http.Request, feed *screenFeed, bases []consoleRow, sources []consoleProjectSource, seen map[string]bool) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	signals := newConsoleSignals()
	signals.hub, signals.parent = s.hub, s
	s.mu.Lock()
	s.streams[signals] = seen
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.streams, signals); s.mu.Unlock() }()
	var watchers sync.WaitGroup
	for _, source := range sources {
		watchers.Go(func() { signals.watch(ctx, source.Path, "") })
	}
	signals.stream(w, r, feed, bases)
	cancel()
	watchers.Wait()
}

func (s *consoleSignals) watch(ctx context.Context, project, address string) {
	retry := time.NewTicker(10 * time.Second)
	defer retry.Stop()
	s.watchTicks(ctx, project, address, retry.C)
}

func (s *consoleSignals) watchTicks(ctx context.Context, project, address string, retry <-chan time.Time) {
	input := make(chan struct{})
	var conn net.Conn
	dial := func() {
		var err error
		conn, err = dialProjectWake(ctx, project, address)
		if err != nil {
			conn = nil
			return
		}
		s.change(project, []string{"run.state"})
		s.publish(2)
		go consoleWakeRead(ctx, conn, input)
	}
	dial()
	defer func() {
		if conn != nil {
			_ = conn.Close()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-input:
			_ = conn.Close()
			conn = nil
			s.change(project, []string{"run.state"})
			s.publish(2)
		case <-retry:
			if conn == nil {
				dial()
			}
		}
	}
}

func consoleWakeRead(ctx context.Context, conn net.Conn, input chan<- struct{}) {
	var b [4096]byte
	for {
		if _, err := conn.Read(b[:]); err != nil {
			select {
			case input <- struct{}{}:
			case <-ctx.Done():
			}
			return
		}
	}
}
