package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type consoleSignals struct {
	mu        sync.Mutex
	listeners map[chan struct{}]uint8
}

func newConsoleSignals() *consoleSignals {
	return &consoleSignals{listeners: map[chan struct{}]uint8{}}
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

func (s *consoleSignals) stream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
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
		case <-ch:
			bits := take()
			if bits&1 != 0 {
				text += "event: changed\ndata:\n\n"
			}
			if bits&2 != 0 {
				text += "event: engine\ndata:\n\n"
			}
			if bits&4 != 0 {
				text += "event: ui\ndata:\n\n"
			}
		}
		control := http.NewResponseController(w)
		_ = control.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := fmt.Fprint(w, text); err != nil {
			return
		}
		if err := control.Flush(); err != nil {
			return
		}
	}
}

func (s *consoleSignals) projectStream(w http.ResponseWriter, r *http.Request, project string) {
	request, id, explicit, err := consoleDetailRequest(r)
	if err != nil || request.URL.RawQuery != "" {
		consoleJSON(w, nil, consoleInvalid("invalid event project query"), http.StatusBadRequest)
		return
	}
	if !explicit {
		s.stream(w, r)
		return
	}
	registry := consoleProjectSources(project)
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
	if len(sources) == 1 && sources[0].Current {
		s.stream(w, r)
		return
	}
	for _, source := range sources {
		contract, err := projectExecutionContract(r.Context(), source.Path)
		if err != nil || contract != 1 {
			consoleJSON(w, nil, consoleInvalid("project does not support execution events"), http.StatusBadRequest)
			return
		}
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	signals := newConsoleSignals()
	var watchers sync.WaitGroup
	for _, source := range sources {
		watchers.Go(func() { signals.watch(ctx, source.Path, "") })
	}
	signals.stream(w, r)
	cancel()
	watchers.Wait()
}

func (s *consoleSignals) watch(ctx context.Context, project, address string) {
	retry, fallback := time.NewTicker(10*time.Second), time.NewTicker(60*time.Second)
	defer retry.Stop()
	defer fallback.Stop()
	s.watchTicks(ctx, project, address, retry.C, fallback.C)
}

func (s *consoleSignals) watchTicks(ctx context.Context, project, address string, retry, fallback <-chan time.Time) {
	input := make(chan bool)
	var conn net.Conn
	dial := func() {
		var err error
		conn, err = dialProjectWake(ctx, project, address)
		if err != nil {
			conn = nil
			return
		}
		s.publish(3)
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
		case live := <-input:
			if live {
				s.publish(1)
			} else {
				_ = conn.Close()
				conn = nil
				s.publish(2)
			}
		case <-retry:
			if conn == nil {
				dial()
			}
		case <-fallback:
			if conn == nil {
				s.publish(1)
			}
		}
	}
}

func consoleWakeRead(ctx context.Context, conn net.Conn, input chan<- bool) {
	var b [1]byte
	for {
		_, err := conn.Read(b[:])
		select {
		case input <- err == nil:
		case <-ctx.Done():
			return
		}
		if err != nil {
			return
		}
	}
}
