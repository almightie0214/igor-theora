package main

import (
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

func serveChild(ctx context.Context, project string, deps engine.Deps, port *wakePort, query func(context.Context, string) (codex.Quota, error), due func() []string, executables ...func() (string, error)) error {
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
	signals := &childSignals{project: project, wake: wake, ctx: ctx, cancel: cancel, store: deps.Store, query: query, due: due, now: time.Now}
	defer signals.close()
	after := deps.AfterTick
	deps.AfterTick = func() {
		signals.check()
		signals.poll()
		port.tick()
		if after != nil {
			after()
		}
	}
	e := engine.New(deps)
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

// Both wake and tick call check; tick also calls poll. One quota job (a
// refresh or the ten-minute query) shares the child's auth objects.
type childSignals struct {
	mu              sync.Mutex
	project, wake   string
	ctx             context.Context
	cancel          context.CancelFunc
	store           *store.Store
	query           func(context.Context, string) (codex.Quota, error)
	due             func() []string
	done            chan struct{}
	polling, halted bool
	now             func() time.Time
}

func (s *childSignals) check() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(runtimePath(s.project, "halt")); err == nil {
		s.halted = true
		s.cancel()
		return
	}
	if _, err := os.Stat(runtimePath(s.project, "stop")); err == nil {
		s.cancel()
		return
	}
	if s.ctx.Err() != nil {
		return
	}
	// A running ten-minute query leaves the refresh request for a later check.
	if s.busy() && s.polling {
		return
	}
	if err := os.Remove(runtimePath(s.project, "quota")); err != nil {
		return
	}
	if s.busy() {
		return
	}
	s.done, s.polling = make(chan struct{}), false
	go func(done chan struct{}) { defer close(done); s.refresh() }(s.done)
}

// busy reports a running quota job. Caller holds the mutex.
func (s *childSignals) busy() bool {
	if s.done == nil {
		return false
	}
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

// poll starts the ten-minute query of skipped accounts on a tick (§17.39-4).
// A running job covers it. The wake follows the job's end so that a refresh
// request left by check starts on the next check.
func (s *childSignals) poll() {
	if s.due == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil || s.busy() {
		return
	}
	keys := s.due()
	if len(keys) == 0 {
		return
	}
	s.done, s.polling = make(chan struct{}), true
	go func(done chan struct{}) {
		dir := filepath.Join(s.project, ".theora", "config")
		queried := false
		for _, key := range keys {
			name, _, _ := strings.Cut(key, "-")
			if s.ctx.Err() != nil {
				break
			}
			queried = s.queryAccount(dir, name, key) || queried
		}
		close(done)
		// No query, no change: a wake would only start the next tick's poll.
		if queried {
			connectProjectWake(s.project, s.wake)
		}
	}(s.done)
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
	dir := filepath.Join(s.project, ".theora", "config")
	for _, name := range []string{"codex", "claude", "xai"} {
		for _, key := range accountFiles(dir, name) {
			if s.ctx.Err() != nil {
				return
			}
			s.queryAccount(dir, name, key)
		}
	}
}

// queryAccount queries and saves one account whose auth file exists and
// reports whether it queried.
func (s *childSignals) queryAccount(dir, name, key string) bool {
	if !accountFileExists(dir, name, key) {
		return false
	}
	_, number, _ := accountNumberFromKey(name, key)
	if auth, err := codex.LoadAuth(filepath.Join(dir, accountFileName(name, number, ".json"))); err == nil && auth.IsAPIKey() {
		return false
	}
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	q, err := s.query(ctx, key)
	cancel()
	saveQueried(s.ctx, s.store, key, q, err, s.now())
	return true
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
// (§17.39-3), and success replaces the memory copy as SaveQuota does.
func (p *fileProvider) quota(ctx context.Context, key string) (codex.Quota, error) {
	name, _, _ := strings.Cut(key, "-")
	_, number, ok := accountNumberFromKey(name, key)
	if !ok || (name != "codex" && name != "claude" && name != "xai") {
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
