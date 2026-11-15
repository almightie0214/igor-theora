package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const cacheRefreshInterval = 4*time.Minute + 30*time.Second

type cacheSnapshot struct {
	runID           int64
	request         codex.Request
	previous        codex.Request
	at              time.Time
	provider        observedProvider
	basis           agent.CacheBasis
	spent           float64
	reserved        float64
	refreshes       int
	mainSeen        bool
	pending, failed bool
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
	if !s.mainSeen {
		return nil, nil
	}
	s.request.Refresh, s.request.Fallback = true, nil
	return s, nil
}

func (s *cacheSnapshot) read(events []store.Event, requests []codex.Request) error {
	index, pendingRefreshes := 0, 0
	var request codex.Request
	var at time.Time
	for _, event := range events {
		switch event.Kind {
		case agent.ModelRequest:
			request, at = requests[index], event.At
			index++
			s.failed = s.failed || s.pending
			if agent.CheckpointRequest(request) {
				s.basis.Compacted = true
			} else if request.Refresh {
				pendingRefreshes++
				s.applyRefresh(request, at, nil)
			} else {
				s.mainSeen = true
				pendingRefreshes = 0
				s.request = codex.Request{}
				s.at, s.basis = time.Time{}, agent.CacheBasis{}
				s.spent, s.reserved, s.refreshes, s.pending, s.failed = 0, 0, 0, false, false
			}
		case agent.ModelResponse:
			if agent.CheckpointRequest(request) {
				continue
			}
			var record struct {
				codex.Response
				Sent time.Time
			}
			if err := json.Unmarshal([]byte(event.Payload), &record); err != nil {
				return err
			}
			resp := record.Response
			if request.Refresh || resp.Refresh {
				if request.Refresh {
					pendingRefreshes--
				}
				if resp.Target() == s.basis.Response.Target() && event.At.After(s.basis.RespondedAt) {
					s.basis.RespondedAt = event.At
				}
				s.applyRefresh(request, record.Sent, &resp)
			} else {
				s.basis = agent.CacheBasis{Request: request, At: at, Response: resp, RespondedAt: event.At}
				s.request, s.at = request, at
				s.request.Provider, s.request.Model = resp.Provider, resp.Model
				s.request.Effort, s.request.ServiceTier, s.request.CacheTTL = resp.Effort, resp.ServiceTier, resp.CacheTTL
			}
		}
	}
	if pendingRefreshes > 0 {
		s.basis.RespondedAt = time.Time{}
	}
	return nil
}

// Applies one Refresh request or its recorded response to the running cost and basis.
func (s *cacheSnapshot) applyRefresh(request codex.Request, at time.Time, resp *codex.Response) {
	r, w, _ := codex.CacheRates(s.request.Provider, s.request.Model)
	if resp == nil {
		s.reserved = w * float64(s.basis.Response.Usage.Input)
		s.spent += s.reserved
		s.refreshes++
		s.pending = true
		return
	}
	reserved := s.reserved
	s.spent -= reserved
	s.reserved, s.pending = 0, false
	if resp.Target() != s.basis.Response.Target() {
		s.refreshes--
		return
	}
	if resp.Usage.Input > 0 {
		u := resp.Usage
		write := u.CacheWrite5m + u.CacheWrite1h
		s.spent += float64(u.CachedInput)*r + float64(write)*w + float64(u.Input-u.CachedInput-write)
	} else {
		s.spent += reserved
	}
	s.failed = s.failed || resp.Status == "failed"
	if resp.Status != "failed" && !s.at.IsZero() {
		s.basis.RefreshRequest, s.basis.RefreshTarget, s.basis.RefreshAt = &request, resp.Target(), at
	}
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
	s, err := e.latestImplementCache(ctx, a.task, runs, a.runID)
	if err != nil || s == nil || s.at.IsZero() {
		return nil, err
	}
	return &s.basis, nil
}

func (e *Engine) startCache(ctx context.Context, s *cacheSnapshot, end time.Time) func() {
	if s == nil || s.request.CacheTTL == "" || s.pending || s.failed || ctx.Err() != nil || (!end.IsZero() && !e.deps.Clock.Now().Before(end)) {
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
		if !s.affordsRefresh() {
			r, w, _ := codex.CacheRates(s.request.Provider, s.request.Model)
			e.deps.Logger.Warn("cache refresh stopped: cost cap", "task", s.provider.task, "run", s.runID, "refreshes", s.refreshes, "spent", s.spent, "budget", (w-r)*float64(s.basis.Response.Usage.Input))
			return nil
		}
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
		if err := e.refreshCache(ctx, &s); err != nil {
			return err
		}
	}
}

func (e *Engine) refreshCache(ctx context.Context, s *cacheSnapshot) error {
	payload, err := agent.BuildRequestRefs(&s.previous, nil, nil, s.request)
	if err != nil {
		return err
	}
	if err := e.deps.Store.AppendEvent(ctx, s.runID, agent.ModelRequest, string(payload), s.at); err != nil {
		return err
	}
	s.applyRefresh(s.request, s.at, nil)
	s.at = e.deps.Clock.Now()
	resp, err := s.provider.Complete(ctx, s.request)
	if err != nil {
		return err
	}
	resp.Refresh, resp.Items = true, nil
	payload, err = json.Marshal(agent.RefreshResponse(resp, s.at))
	if err != nil {
		return err
	}
	// A completed call's cost must survive cancellation at the round boundary.
	writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := e.deps.Store.AppendEvent(writeCtx, s.runID, agent.ModelResponse, string(payload), e.deps.Clock.Now()); err != nil {
		return err
	}
	s.applyRefresh(s.request, s.at, &resp)
	s.previous = s.request
	if resp.Status == "failed" {
		return fmt.Errorf("cache refresh failed: %s", resp.Error)
	}
	return nil
}

func (s *cacheSnapshot) affordsRefresh() bool {
	r, w, _ := codex.CacheRates(s.request.Provider, s.request.Model)
	i := float64(s.basis.Response.Usage.Input)
	return i > 0 && s.spent+r*i <= (w-r)*i+1e-9*i
}

func (e *Engine) latestImplementCache(ctx context.Context, task graph.Task, runs []store.Run, before int64) (*cacheSnapshot, error) {
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage != "implement" || (before != 0 && run.ID >= before) {
			continue
		}
		p := observedProvider{engine: e, task: task.GoalID + "/" + task.ID, run: run.ID, stage: "implement"}
		s, err := e.runCacheSnapshot(ctx, run.ID, p)
		if err != nil {
			return nil, err
		}
		if s != nil {
			return s, nil
		}
	}
	return nil, nil
}
