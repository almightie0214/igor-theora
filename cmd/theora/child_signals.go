package main

import (
	"context"
	"errors"
	"os"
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
	for _, name := range []string{"codex", "claude", "xai"} {
		if s.ctx.Err() != nil {
			break
		}
		if _, err := os.Stat(authPath(s.project, name)); errors.Is(err, os.ErrNotExist) {
			continue
		}
		ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
		q, err := s.query(ctx, name)
		cancel()
		if err != nil {
			message, _ := codex.Redact(err.Error()).(string)
			_ = s.store.SaveQuotaError(s.ctx, name, strings.NewReplacer("\n", " ", "\r", " ").Replace(message), s.now())
		} else {
			_ = s.store.SaveQuota(s.ctx, name, storedQuota(q), s.now())
		}
	}
	connectWake(s.wake)
}

func storedQuota(q codex.Quota) store.Quota {
	value := store.Quota{Plan: q.Plan, Credits: q.Credits}
	for _, w := range q.Windows {
		value.Windows = append(value.Windows, store.QuotaWindow{Label: w.Label, UsedPercent: w.UsedPercent, ResetsAt: w.ResetsAt, Severity: w.Severity})
	}
	return value
}

func (p *fileProvider) quota(ctx context.Context, name string) (codex.Quota, error) {
	client, err := p.client(ctx, name)
	if err != nil {
		return codex.Quota{}, err
	}
	return client.Quota(ctx)
}
