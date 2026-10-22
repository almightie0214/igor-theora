package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

func serveChild(ctx context.Context, project string, deps engine.Deps, port *wakePort, query func(context.Context, string) (codex.Quota, error), executables ...func() (string, error)) error {
	executable := os.Executable
	if len(executables) > 0 {
		executable = executables[0]
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	wake := ""
	if contract, err := deps.Store.ExecutionControl(ctx); err != nil {
		return err
	} else if contract.Contract == 0 {
		wake = port.listener.Addr().String()
	}
	ticker := time.NewTicker(portalPollInterval)
	defer ticker.Stop()
	signals := &childSignals{project: project, wake: wake, ctx: ctx, cancel: cancel, store: deps.Store, query: query, now: time.Now, wakeup: make(chan struct{}, 1), ticks: ticker.C}
	signals.start()
	defer signals.close()
	after := deps.AfterTick
	deps.AfterTick = func() {
		signals.check()
		if after != nil {
			after()
		}
	}
	e := engine.New(deps)
	signals.reload = e.Reload
	go port.serve(func() { signals.check(); e.Wake() })
	defer port.close()
	signals.check()
	err := e.Run(ctx)
	signals.mu.Lock()
	halted := signals.halted
	signals.mu.Unlock()
	if halted {
		return childHaltBinary(project, executable, deps.Logger)
	}
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return nil
	}
	return err
}

func childHaltBinary(project string, executable func() (string, error), logger *slog.Logger) error {
	binary, err := executable()
	if err != nil {
		return fmt.Errorf("halt executable: %w", err)
	}
	if _, err := gate.BinaryWithin(runtimePath(project, ""), binary); err != nil {
		if logger == nil {
			logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
		}
		logger.Warn("halt binary outside runtime", "error", err)
		return fmt.Errorf("halt binary outside runtime: %w", err)
	}
	return &engine.ErrRestartInto{Binary: binary}
}

// check raises the round marks the wake and tick paths ask for and leaves the
// work to the one worker, so a signal that arrives during a round is not lost.
// Wake and tick both call it.
type childSignals struct {
	mu            sync.Mutex
	project, wake string
	ctx           context.Context
	cancel        context.CancelFunc
	store         *store.Store
	query         func(context.Context, string) (codex.Quota, error)
	reload        func()
	done          chan struct{}
	halted        bool
	now           func() time.Time
	// requests are the rounds waiting to run: all is every account and hive is
	// the 30 second session poll. all already covers hive.
	requests pollRequests
	wakeup   chan struct{}
	ticks    <-chan time.Time
	// rounds receives the requests each finished round consumed. A test joins
	// rounds and checks what the boundary folded in; production leaves it nil.
	rounds chan pollRequests
	// stopped is the session content whose poll the portal rejected, per Hive
	// account key. The periodic poll waits until a login replaces that file.
	stopped map[string][]byte
}

type pollRequests struct{ all, hive bool }

func (s *childSignals) check() {
	if s.control() {
		return
	}
	if err := os.Remove(runtimePath(s.project, "quota")); err != nil {
		return
	}
	s.mark(true)
}

// control handles the halt, stop, and reload signals and reports whether the
// check ends there. Caller holds no mutex.
func (s *childSignals) control() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(runtimePath(s.project, "halt")); err == nil {
		s.halted = true
		s.cancel()
		return true
	}
	if _, err := os.Stat(runtimePath(s.project, "stop")); err == nil {
		s.cancel()
		return true
	}
	if s.ctx.Err() != nil {
		return true
	}
	if err := os.Remove(runtimePath(s.project, "reload")); err == nil && s.reload != nil {
		s.reload()
	}
	return false
}

// mark raises one round request and wakes the worker.
func (s *childSignals) mark(all bool) {
	s.mu.Lock()
	if all {
		s.requests.all = true
	} else {
		s.requests.hive = true
	}
	s.mu.Unlock()
	select {
	case s.wakeup <- struct{}{}:
	default:
	}
}

// take reads and clears the raised requests at one boundary. A tick that
// arrived while the last round ran left no mark of its own: the timer channel
// still holds it, so it is folded into this request set here. That is what makes
// a tick and a manual signal raised during a round one full round.
func (s *childSignals) take() (all, hive bool) {
	s.mu.Lock()
	all, hive = s.requests.all, s.requests.hive
	s.requests = pollRequests{}
	s.mu.Unlock()
	for draining := true; draining; {
		select {
		case _, ok := <-s.ticks:
			draining = ok
			hive = hive || ok
		default:
			draining = false
		}
	}
	return all, hive
}

// start opens the child's one quota worker.
func (s *childSignals) start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done != nil {
		return
	}
	done := make(chan struct{})
	s.done = done
	go func() { defer close(done); s.poll() }()
}

// poll runs the requests left standing and otherwise waits for a mark or the 30
// second session tick. The execution ctx ends it and close joins it.
func (s *childSignals) poll() {
	for s.ctx.Err() == nil {
		all, hive := s.take()
		if all || hive {
			if all {
				s.refresh()
			} else {
				s.pollSessions()
			}
			// The test joins a round through this notice; production has none.
			if s.rounds != nil {
				s.rounds <- pollRequests{all: all, hive: hive}
			}
			continue
		}
		select {
		case <-s.ctx.Done():
			return
		case _, ok := <-s.ticks:
			if !ok {
				return
			}
			s.mark(false)
		case <-s.wakeup:
		}
	}
}

func (s *childSignals) close() {
	s.cancel()
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done != nil {
		<-done
	}
}

// refresh is one round over every account that can be queried, Hive sessions
// included.
func (s *childSignals) refresh() {
	defer connectProjectWake(s.project, s.wake)
	dir := settingsDir(s.project)
	for _, name := range accountProviders {
		for _, key := range accountFiles(dir, name) {
			if s.ctx.Err() != nil {
				return
			}
			s.queryAccount(dir, name, key, true)
		}
	}
}

// pollSessions is one round over the Hive accounts that saved a portal session.
func (s *childSignals) pollSessions() {
	defer connectProjectWake(s.project, s.wake)
	dir := settingsDir(s.project)
	for _, key := range accountFiles(dir, "hive") {
		if s.ctx.Err() != nil {
			return
		}
		s.queryAccount(dir, "hive", key, false)
	}
}

// queryAccount queries and saves one account whose auth file exists and whose
// preset states a quota endpoint or whose Hive portal session reads a balance.
// A manual round also polls an account whose session the portal rejected, so
// the account's completion is observable.
func (s *childSignals) queryAccount(dir, name, key string, manual bool) {
	if !accountFileExists(dir, name, key) {
		return
	}
	_, number, _ := accountNumberFromKey(name, key)
	if auth, err := codex.LoadAuth(filepath.Join(dir, accountFileName(name, number, ".json"))); err == nil && providerOptions(name, auth).QuotaURL == "" {
		session, err := readPortalSession(dir, name, key)
		if err != nil || !manual && s.portalStopped(key, session) {
			return
		}
		s.pollAccount(key, session)
		return
	}
	s.pollAccount(key, nil)
}

// pollAccount queries one account and saves the result. session is the saved
// portal content this round read, nil for an account without a session; only a
// session round can stop or clear the periodic round.
func (s *childSignals) pollAccount(key string, session []byte) {
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	q, err := s.query(ctx, key)
	cancel()
	if session != nil {
		s.applyPortal(key, session, &err)
	}
	saveQueried(s.ctx, s.store, key, q, err, s.now())
}

// applyPortal records the session content the request actually sent when the
// portal rejected it, so the periodic round waits for a login to write another
// file, and lifts that stop once that same content is polled successfully. A
// rejected round never writes the session file, so this engine's own cookie
// refresh cannot lift its stop. The marker comes from the rejection itself: the
// pre-check read stops being the request's snapshot as soon as a login replaces
// the file, and a marker on those bytes would re-poll the file just refused.
func (s *childSignals) applyPortal(key string, session []byte, err *error) {
	var rejected *portalRejected
	if errors.As(*err, &rejected) {
		s.mu.Lock()
		if s.stopped == nil {
			s.stopped = make(map[string][]byte)
		}
		s.stopped[key] = rejected.session
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if *err == nil && s.stopped != nil && bytes.Equal(s.stopped[key], session) {
		delete(s.stopped, key)
	}
}

func (s *childSignals) portalStopped(key string, session []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	stopped, ok := s.stopped[key]
	return ok && bytes.Equal(stopped, session)
}

// accountFileExists reports whether key names an account of provider name
// whose auth file is present. A logged-out account keeps its quota row only.
func accountFileExists(dir, name, key string) bool {
	_, number, ok := accountNumberFromKey(name, key)
	if !ok {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, accountFileName(name, number, ".json")))
	return !errors.Is(err, os.ErrNotExist)
}

func storedQuota(q codex.Quota) store.Quota {
	value := store.Quota{Plan: q.Plan, Credits: q.Credits, CreditState: q.CreditState}
	for _, w := range q.Windows {
		value.Windows = append(value.Windows, store.QuotaWindow{Label: w.Label, UsedPercent: w.UsedPercent, ResetsAt: w.ResetsAt, Severity: w.Severity})
	}
	return value
}

// quota queries one account. Success and failure both count as its last query
// (§8.5), and success replaces the memory copy as SaveQuota does.
func (p *fileProvider) quota(ctx context.Context, key string) (codex.Quota, error) {
	name, _, _ := strings.Cut(key, "-")
	_, number, ok := accountNumberFromKey(name, key)
	if !ok || !loginProviderName(name) {
		return codex.Quota{}, fmt.Errorf("invalid quota account key %q", key)
	}
	if err := ctx.Err(); err != nil {
		return codex.Quota{}, err
	}
	p.mu.Lock()
	p.queried[key] = p.now()
	file := p.files[key]
	if file == nil {
		file = &providerFile{path: filepath.Join(p.dir, accountFileName(name, number, ".json"))}
		p.files[key] = file
	}
	p.mu.Unlock()
	if q, used, err := portalRound(ctx, p.dir, key, p.portalBase, p.now()); used != nil {
		if err == nil {
			p.keepQueried(key, q)
		}
		return q, err
	}
	client, err := p.loadClient(name, file)
	if err != nil {
		return codex.Quota{}, err
	}
	p.updateUserAgent(ctx, name, file)
	q, err := client.Quota(ctx)
	if err == nil {
		p.keepQueried(key, q)
	}
	return q, err
}
