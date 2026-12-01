package engine

import (
	"context"
	"encoding/json"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) runCacheBasis(ctx context.Context, run int64) (*agent.CacheBasis, error) {
	events, err := e.deps.Store.Events(ctx, run)
	if err != nil {
		return nil, err
	}
	requests, err := RunRequests(events)
	if err != nil {
		return nil, err
	}
	var basis *agent.CacheBasis
	var request codex.Request
	var at time.Time
	index, pendingRefreshes := 0, 0
	for _, event := range events {
		switch event.Kind {
		case agent.ModelRequest:
			request, at = requests[index], event.At
			index++
			if request.Refresh {
				pendingRefreshes++
				continue
			}
			if agent.CheckpointRequest(request) {
				if basis != nil {
					basis.Compacted = true
				}
			} else {
				basis = &agent.CacheBasis{}
				pendingRefreshes = 0
			}
		case agent.ModelResponse:
			if request.Refresh {
				pendingRefreshes--
			}
			basis, err = cacheResponseBasis(basis, request, at, event)
			if err != nil {
				return nil, err
			}
		}
	}
	if basis != nil && pendingRefreshes > 0 {
		basis.RespondedAt = time.Time{}
	}
	return basis, nil
}

func cacheResponseBasis(basis *agent.CacheBasis, request codex.Request, at time.Time, event store.Event) (*agent.CacheBasis, error) {
	if agent.CheckpointRequest(request) {
		return basis, nil
	}
	var response codex.Response
	if err := json.Unmarshal([]byte(event.Payload), &response); err != nil {
		return nil, err
	}
	if request.Refresh || response.Refresh {
		if basis != nil && response.Target() == basis.Response.Target() && event.At.After(basis.RespondedAt) {
			basis.RespondedAt = event.At
		}
		return basis, nil
	}
	return &agent.CacheBasis{Request: request, At: at, Response: response, RespondedAt: event.At}, nil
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
		if run.Stage != "implement" || (a.runID != 0 && run.ID >= a.runID) {
			continue
		}
		basis, err := e.runCacheBasis(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		if basis != nil {
			if basis.At.IsZero() {
				return nil, nil
			}
			return basis, nil
		}
	}
	return nil, nil
}
