package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/store"
)

func serveChild(ctx context.Context, project string, deps engine.Deps, port *wakePort, query func(context.Context, string) (codex.Quota, error)) error {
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
	return finishChild(ctx, deps, halted, err)
}

func finishChild(ctx context.Context, deps engine.Deps, halted bool, err error) error {
	var restart *engine.ErrRestartInto
	if halted || !errors.As(err, &restart) {
		if cleanErr := clearChildCandidate(ctx, deps); cleanErr != nil {
			return fmt.Errorf("child cleanup after %v: %w", err, cleanErr)
		}
	}
	if halted {
		return &engine.ErrRestartInto{}
	}
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return nil
	}
	return err
}

func clearChildCandidate(ctx context.Context, deps engine.Deps) (err error) {
	revision := engine.BinaryRevision()
	if deps.Revision != nil {
		revision = deps.Revision()
	}
	if revision == "" || deps.BinaryPath == "" {
		return nil
	}
	cleanup, cancel := deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	exists, err := deps.Git.CommitExists(cleanup, revision)
	if err != nil || !exists {
		return err
	}
	// The installing parent owns this lock until it has observed a quick failure or steady operation.
	// Waiting here would keep that parent from observing this child's exit.
	release, acquired, err := codex.TryLockFile(deps.BinaryPath + ".lock")
	if err != nil {
		return err
	}
	if !acquired {
		return errors.New("binary installation in progress")
	}
	defer func() { err = errors.Join(err, release()) }()
	err = os.Remove(deps.BinaryPath + ".new")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// One worker owns the rounds; a signal during a round only raises a mark, so it is not lost.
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
	// all already covers the portal session poll.
	requests pollRequests
	wakeup   chan struct{}
	ticks    <-chan time.Time
	// A test seam: production leaves it nil.
	rounds chan pollRequests
	// Session content whose poll the portal rejected; the periodic poll waits until a login replaces that file.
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

// Caller holds no mutex.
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

// A tick that arrived during the last round is still in the timer channel, so it is folded in here (§8.5).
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

func (s *childSignals) pollSessions() {
	defer connectProjectWake(s.project, s.wake)
	dir := settingsDir(s.project)
	for provider := range portalProviders {
		for _, key := range accountFiles(dir, provider) {
			if s.ctx.Err() != nil {
				return
			}
			if _, err := readPortalSession(dir, provider, key); err == nil {
				s.queryAccount(dir, provider, key, false)
			}
		}
	}
}

// A manual round also polls an account whose session the portal rejected, so its completion is observable (§8.5).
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

// Only a session round can stop or clear the periodic poll; session is nil without one.
func (s *childSignals) pollAccount(key string, session []byte) {
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	q, err := s.query(ctx, key)
	cancel()
	if session != nil {
		s.applyPortal(key, session, &err)
	}
	saveQueried(s.ctx, s.store, key, q, err, s.now())
}

// The marker is the session the request sent, so a login that replaced the file is not what the next tick compares (§8.5).
// A rejected round never writes the session file, so this engine's own cookie refresh cannot lift the stop.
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

// A logged-out account keeps its quota row only.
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

// Success and failure both count as the account's last query (§8.5).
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
