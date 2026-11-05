package main

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

func consoleEventsRoutes() []consoleRoute {
	return []consoleRoute{{path: "/events", method: http.MethodGet,
		serve: func(w http.ResponseWriter, r *http.Request, target consoleTarget, _ *consoleControl) {
			target.signals.projectStream(w, r, target.Path)
		},
	}}
}

type consoleSignals struct {
	ctx       context.Context
	mu        sync.Mutex
	listeners map[chan struct{}]uint8
	hub       *changeHub
	screens   map[string]*screenSource
	notices   map[*consoleNotice]bool
	commits   *noticeCommits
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
		if !slices.ContainsFunc(tables, func(table string) bool {
			return slices.Contains(n.tables, table) && (table == "projects" || n.project == project)
		}) {
			continue
		}
		select {
		case n.wake <- struct{}{}:
		default:
		}
	}
}

type noticeCommits struct {
	paths   map[string]bool
	pending map[string]bool
	wake    chan struct{}
	jev     *jevWarning
}

func noticeProjectKey(path string) string { return strings.ToLower(filepath.Clean(path)) }

func (s *consoleSignals) committed(project string, tables []string) {
	if slices.Contains(tables, "projects") {
		return
	}
	path, err := consoleProjectPath(project)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := noticeProjectKey(path)
	if s.commits == nil || !s.commits.paths[key] {
		return
	}
	s.commits.pending[key] = true
	select {
	case s.commits.wake <- struct{}{}:
	default:
	}
}

func (s *consoleSignals) takeCommits() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	paths := s.commits.pending
	s.commits.pending = map[string]bool{}
	select {
	case <-s.commits.wake:
	default:
	}
	return paths
}

func (s *consoleSignals) noticePaths(paths map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.commits.paths = paths
}

func newConsoleSignals(ctx context.Context) *consoleSignals {
	return &consoleSignals{ctx: ctx, listeners: map[chan struct{}]uint8{}}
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

func (s *consoleSignals) stream(w http.ResponseWriter, r *http.Request, feed *screenFeed, bases []consoleRow, refs []*screenSource) {
	w.Header().Set("Content-Type", "text/event-stream")
	text, err := screenText([]screenMessage{{"base", consoleRow{"sources": bases}}})
	if err != nil || !consoleStreamWrite(w, text) {
		return
	}
	for _, src := range refs {
		src.notice([]string{"repo"})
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
			if bits&4 != 0 {
				text += "event: ui\ndata:\n\n"
			}
		}
		if !consoleStreamWrite(w, text) {
			return
		}
	}
}

func screenStreamSources(r *http.Request, registry consoleProjects) ([]consoleProjectSource, error) {
	request, id, explicit, err := consoleDetailRequest(r)
	if err != nil || request.URL.RawQuery != "" {
		return nil, consoleInvalid("invalid event project query")
	}
	if !explicit {
		source, resolveErr := registry.resolve("")
		if resolveErr != nil {
			return nil, resolveErr
		}
		id = source.ID
	}
	var sources []consoleProjectSource
	seen := make(map[string]bool)
	for id := range strings.SplitSeq(id, ",") {
		source, err := registry.resolve(id)
		if id == "" || err != nil || source.Error != "" {
			return nil, consoleInvalid("unknown or unreadable event project")
		}
		if !seen[source.ID] {
			sources = append(sources, source)
			seen[source.ID] = true
		}
	}
	return sources, nil
}

func (s *consoleSignals) projectStream(w http.ResponseWriter, r *http.Request, project string) {
	registry := consoleProjectSources(project)
	sources, err := screenStreamSources(r, registry)
	if err != nil {
		consoleJSON(w, nil, err, http.StatusBadRequest)
		return
	}
	stop, err := newConsoleStream(r.Context(), w)
	if err != nil {
		if r.Context().Err() == nil {
			consoleJSON(w, nil, err, http.StatusInternalServerError)
		}
		return
	}
	defer stop()
	feed := newScreenFeed()
	refs := []*screenSource{}
	defer func() { s.screenRemove(refs, feed) }()
	bases := []consoleRow{}
	for _, source := range sources {
		src, err := s.screenSource(r.Context(), registry, source)
		if err != nil {
			return
		}
		refs = append(refs, src)
		base, err := src.base(r.Context(), feed)
		if err != nil {
			if r.Context().Err() != nil || s.ctx.Err() != nil {
				return
			}
			// A closed SSE response lets EventSource retry; an HTTP error here would stop automatic reconnect.
			w.Header().Set("Content-Type", "text/event-stream")
			consoleStreamWrite(w, ": base read failed\n\n")
			return
		}
		bases = append(bases, base)
	}
	s.stream(w, r, feed, bases, refs)
}

// The UI owns engine connections; opening or closing a browser must not change their number.
func (s *consoleSignals) watchProjects(ctx context.Context, project string) (func(), error) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); s.watch(ctx, project) }()
	return func() { cancel(); <-done }, nil
}

func (s *consoleSignals) engineChanged(project string) {
	for _, source := range consoleProjectSources(project).Sources {
		s.change(source.Path, []string{"run.state"})
	}
}

func (s *consoleSignals) watch(ctx context.Context, project string) {
	retry := time.NewTicker(10 * time.Second)
	defer retry.Stop()
	s.watchTicks(ctx, project, retry.C)
}

func (s *consoleSignals) watchTicks(ctx context.Context, project string, retry <-chan time.Time) {
	input := make(chan struct{})
	var conn net.Conn
	var readDone chan struct{}
	dial := func() {
		// UI monitoring never uses an injected wake address.
		endpoint, err := readExecutionEndpoint()
		if err != nil {
			return
		}
		conn, err = (&net.Dialer{Timeout: wakeTimeout}).DialContext(ctx, "tcp", endpoint.Address)
		if err != nil {
			conn = nil
			return
		}
		s.engineChanged(project)
		readDone = make(chan struct{})
		go func() { defer close(readDone); consoleWakeRead(ctx, conn, input) }()
	}
	dial()
	defer func() {
		if conn != nil {
			_ = conn.Close()
			<-readDone
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-input:
			_ = conn.Close()
			<-readDone
			conn = nil
			s.engineChanged(project)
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
