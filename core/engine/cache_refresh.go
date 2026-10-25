package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

const cacheRefreshInterval = 4*time.Minute + 30*time.Second
const cacheRefreshWindow = time.Hour

type cacheSnapshot struct {
	runID    int64
	request  codex.Request
	previous codex.Request
	at       time.Time
	provider observedProvider
	basis    agent.CacheBasis
}

func (e *Engine) cacheSnapshot(ctx context.Context, a *attemptState) (*cacheSnapshot, error) {
	if a.conversation == nil {
		return nil, nil
	}
	return e.runCacheSnapshot(ctx, a.runID, e.attemptProvider(a, "implementer"))
}

func (e *Engine) runCacheSnapshot(ctx context.Context, run int64, provider observedProvider) (*cacheSnapshot, error) {
	events, err := e.deps.Store.Events(ctx, run)
	if err != nil {
		return nil, err
	}
	requests, err := RunRequests(events)
	if err != nil || len(requests) == 0 {
		return nil, err
	}
	s := &cacheSnapshot{runID: run, previous: requests[len(requests)-1], provider: provider}
	if err := s.read(events, requests); err != nil {
		return nil, err
	}
	if s.at.IsZero() {
		return nil, nil
	}
	s.request.Refresh, s.request.Fallback = true, nil
	return s, nil
}

func (s *cacheSnapshot) read(events []store.Event, requests []codex.Request) error {
	index := 0
	var request codex.Request
	var at time.Time
	for _, event := range events {
		switch event.Kind {
		case agent.ModelRequest:
			request, at = requests[index], event.At
			index++
			if agent.CheckpointRequest(request) {
				s.basis.Compacted = true
			}
		case agent.ModelResponse:
			if agent.CheckpointRequest(request) {
				continue
			}
			var resp codex.Response
			if err := json.Unmarshal([]byte(event.Payload), &resp); err != nil {
				return err
			}
			if request.Refresh || resp.Refresh {
				if resp.Status != "failed" && !s.at.IsZero() {
					req := request
					s.basis.RefreshRequest, s.basis.RefreshTarget, s.basis.RefreshAt = &req, resp.Target(), at
				}
			} else {
				s.basis = agent.CacheBasis{Request: request, At: at, Response: resp}
				s.request, s.at = request, at
				s.request.Provider, s.request.Model = resp.Provider, resp.Model
				s.request.Effort, s.request.ServiceTier, s.request.CacheTTL = resp.Effort, resp.ServiceTier, resp.CacheTTL
			}
		}
	}
	return nil
}

func (e *Engine) runCacheBasis(ctx context.Context, run int64) (*agent.CacheBasis, error) {
	snapshot, err := e.runCacheSnapshot(ctx, run, observedProvider{engine: e})
	if err != nil || snapshot == nil {
		return nil, err
	}
	return &snapshot.basis, nil
}

func (e *Engine) priorCache(ctx context.Context, a *attemptState) (*agent.CacheBasis, error) {
	if a.conversation == nil {
		return nil, nil
	}
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return nil, err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage != "implement" || run.ID >= a.runID {
			continue
		}
		prior := *a
		prior.runID = run.ID
		snapshot, err := e.cacheSnapshot(ctx, &prior)
		if err != nil || snapshot == nil {
			return nil, err
		}
		return &snapshot.basis, nil
	}
	return nil, nil
}

func (e *Engine) startCache(ctx context.Context, s *cacheSnapshot, end time.Time) func() {
	if s == nil || s.request.CacheTTL == "" || ctx.Err() != nil || (!end.IsZero() && !e.deps.Clock.Now().Before(end)) {
		return func() {}
	}
	var cancel context.CancelFunc
	if end.IsZero() {
		ctx, cancel = context.WithCancel(ctx)
	} else {
		ctx, cancel = e.deps.Clock.WithTimeout(ctx, end.Sub(e.deps.Clock.Now()))
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()
		if err := e.keepCache(ctx, *s, end); err != nil {
			e.deps.Logger.Warn("cache refresh stopped", "task", s.provider.task, "run", s.runID, "stage", s.provider.stage, "error", err)
		}
	}()
	return func() { cancel(); <-done }
}

func (e *Engine) keepCache(ctx context.Context, s cacheSnapshot, end time.Time) error {
	if s.basis.RefreshAt.After(s.at) {
		s.at = s.basis.RefreshAt
	}
	for {
		if err := e.deps.Clock.Wait(ctx, s.at.Add(cacheRefreshInterval).Sub(e.deps.Clock.Now())); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !end.IsZero() && !e.deps.Clock.Now().Before(end) {
			return context.DeadlineExceeded
		}
		s.at = e.deps.Clock.Now()
		if err := e.refreshCache(ctx, s); err != nil {
			return err
		}
		s.previous = s.request
	}
}

func (e *Engine) refreshCache(ctx context.Context, s cacheSnapshot) error {
	payload, err := agent.BuildRequestRefs(&s.previous, nil, nil, s.request)
	if err != nil {
		return err
	}
	if err := e.deps.Store.AppendEvent(ctx, s.runID, agent.ModelRequest, string(payload), s.at); err != nil {
		return err
	}
	resp, err := s.provider.Complete(ctx, s.request)
	if err != nil {
		return err
	}
	resp.Refresh, resp.Items = true, nil
	payload, err = json.Marshal(agent.RefreshResponse(resp))
	if err != nil {
		return err
	}
	// A completed call's cost must survive cancellation at the round boundary.
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := e.deps.Store.AppendEvent(writeCtx, s.runID, agent.ModelResponse, string(payload), e.deps.Clock.Now()); err != nil {
		return err
	}
	if err := e.deps.Store.AddRunUsage(writeCtx, s.runID, store.Usage{Input: resp.Usage.Input, Output: resp.Usage.Output, CachedInput: resp.Usage.CachedInput}); err != nil {
		return err
	}
	if resp.Status == "failed" {
		return fmt.Errorf("cache refresh failed: %s", resp.Error)
	}
	return nil
}
