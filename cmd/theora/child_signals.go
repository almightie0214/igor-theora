package main

import (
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
	signals := &childSignals{project: project, wake: port.listener.Addr().String(), ctx: ctx, cancel: cancel, store: deps.Store, query: query, now: time.Now}
	defer signals.close()
	after := deps.AfterTick
	deps.AfterTick = func() {
		signals.check()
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
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return nil
	}
	return err
}

// Both wake and tick call check. One quota job shares the child's auth objects.
type childSignals struct {
	mu            sync.Mutex
	project, wake string
	ctx           context.Context
	cancel        context.CancelFunc
	store         *store.Store
	query         func(context.Context, string) (codex.Quota, error)
	done          chan struct{}
	now           func() time.Time
}

func (s *childSignals) check() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(runtimePath(s.project, "stop")); err == nil {
		s.cancel()
		return
	}
	if s.ctx.Err() != nil {
		return
	}
	if err := os.Remove(runtimePath(s.project, "quota")); err != nil {
		return
	}
	if s.done != nil {
		select {
		case <-s.done:
		default:
			return
		}
	}
	s.done = make(chan struct{})
	go func(done chan struct{}) { defer close(done); s.refresh() }(s.done)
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
	defer connectWake(s.wake)
	dir := filepath.Join(s.project, ".theora", "config")
	for _, name := range []string{"codex", "claude", "xai"} {
		for _, key := range accountFiles(dir, name) {
			if s.ctx.Err() != nil {
				return
			}
			_, number, _ := accountNumberFromKey(name, key)
			if _, err := os.Stat(filepath.Join(dir, accountFileName(name, number, ".json"))); errors.Is(err, os.ErrNotExist) {
				continue
			}
			ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
			q, err := s.query(ctx, key)
			cancel()
			saveQueried(s.ctx, s.store, key, q, err, s.now())
		}
	}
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
