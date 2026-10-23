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
}

func (e *Engine) cacheSnapshot(ctx context.Context, a *attemptState) (*cacheSnapshot, error) {
	if a.conversation == nil {
		return nil, nil
	}
	events, err := e.deps.Store.Events(ctx, a.runID)
	if err != nil {
		return nil, err
	}
	requests, err := RunRequests(events)
	if err != nil || len(requests) == 0 {
		return nil, err
	}
	s := &cacheSnapshot{runID: a.runID, previous: requests[len(requests)-1], provider: e.attemptProvider(a, "implementer")}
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
	index, main := 0, false
	var request codex.Request
	var at time.Time
	for _, event := range events {
		switch event.Kind {
		case agent.ModelRequest:
			req := requests[index]
			index++
			main = !req.Refresh && !agent.CheckpointRequest(req)
			if main {
				request, at = req, event.At
			}
		case agent.ModelResponse:
			if !main {
				continue
			}
			var resp codex.Response
			if err := json.Unmarshal([]byte(event.Payload), &resp); err != nil {
				return err
			}
			if !resp.Refresh {
				s.request, s.at = request, at
				s.request.Provider, s.request.Model = resp.Provider, resp.Model
				s.request.Effort, s.request.ServiceTier, s.request.CacheTTL = resp.Effort, resp.ServiceTier, resp.CacheTTL
			}
		}
	}
	return nil
}

func (e *Engine) startCache(ctx context.Context, s *cacheSnapshot) func() {
	if s == nil {
		return func() {}
	}
	enabled := s.request.Provider == "claude"
	if e.deps.KeepAlive != nil {
		enabled = e.deps.KeepAlive(s.request.Provider)
	}
	if !enabled {
		return func() {}
	}
	ctx, cancel := e.deps.Clock.WithTimeout(ctx, s.at.Add(cacheRefreshWindow).Sub(e.deps.Clock.Now()))
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()
		if err := e.keepCache(ctx, *s); err != nil {
			e.deps.Logger.Warn("cache refresh stopped", "task", s.provider.task, "run", s.runID, "stage", "implement", "error", err)
		}
	}()
	return func() { cancel(); <-done }
}

func (e *Engine) keepCache(ctx context.Context, s cacheSnapshot) error {
	end := s.at.Add(cacheRefreshWindow)
	for {
		if err := e.deps.Clock.Wait(ctx, s.at.Add(cacheRefreshInterval).Sub(e.deps.Clock.Now())); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !e.deps.Clock.Now().Before(end) {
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
	payload, err = json.Marshal(resp)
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
