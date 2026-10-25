package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

const cacheRefreshInterval = 4*time.Minute + 30*time.Second

// Only the worker writes events during an implementer call; join it before
// recording the tool result or continuing the conversation. Without a sink,
// transmissions cannot be accounted for, so retention must not send them.
func (l *loop) keepCache(ctx context.Context) func() error {
	if !writerRole(l.spec.Role) || ctx.Err() != nil || l.lastSent.CacheTTL == "" || l.spec.Sink == nil {
		return func() error { return nil }
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- l.refreshLoop(ctx) }()
	return func() error {
		cancel()
		return <-done
	}
}

func (l *loop) refreshLoop(ctx context.Context) error {
	for {
		wait, stop := l.spec.Clock.WithTimeout(ctx, l.lastRequestAt.Add(cacheRefreshInterval).Sub(l.spec.Clock.Now()))
		<-wait.Done()
		stop()
		if ctx.Err() != nil {
			return nil
		}
		allowed, err := l.refreshAllowed()
		if err != nil || !allowed {
			return err
		}
		providerErr, recordErr := l.refresh(ctx)
		if recordErr != nil {
			return errors.Join(recordErr, providerErr)
		}
		if providerErr != nil {
			if err := l.emit(Note, map[string]string{"cache_refresh_error": providerErr.Error()}); err != nil {
				return errors.Join(err, providerErr)
			}
			return nil
		}
	}
}

func (l *loop) refreshAllowed() (bool, error) {
	read, write, _ := codex.CacheRates(l.lastSent.Provider, l.lastSent.Model)
	input := float64(l.lastSent.Usage.Input)
	spent, refreshes, stopped, err := refreshSpend(l.requests.events, read, write, input)
	if err != nil || stopped {
		return false, err
	}
	budget := (write - read) * input
	if input <= 0 || spent+read*input > budget+1e-9 {
		return false, l.emit(Note, map[string]any{"message": "cache refresh stopped: cost cap", "run": l.spec.RunID, "refreshes": refreshes, "spent": spent, "budget": budget})
	}
	return true, nil
}

func refreshSpend(events []EventRecord, read, write, input float64) (spent float64, refreshes int, stopped bool, err error) {
	pending, failed := false, false
	for _, event := range events {
		switch event.Kind {
		case ModelRequest:
			var req codex.Request
			if err := json.Unmarshal([]byte(event.Payload), &req); err != nil {
				return 0, 0, false, err
			}
			if !req.Refresh && !CheckpointRequest(req) {
				spent, refreshes, pending, failed = 0, 0, false, false
			} else if req.Refresh {
				failed = failed || pending
				spent, refreshes, pending = spent+write*input, refreshes+1, true
			}
		case ModelResponse:
			if !pending {
				continue
			}
			var resp codex.Response
			if err := json.Unmarshal([]byte(event.Payload), &resp); err != nil {
				return 0, 0, false, err
			}
			if !resp.Refresh {
				continue
			}
			if resp.Usage.Input > 0 {
				u := resp.Usage
				cached, written := float64(u.CachedInput), float64(u.CacheWrite5m+u.CacheWrite1h)
				spent += cached*read + written*write + float64(u.Input) - cached - written - write*input
			}
			pending, failed = false, failed || resp.Status == "failed"
		}
	}
	return spent, refreshes, failed || pending, nil
}

// Provider failures end keep-alive without ending the run; recording failures
// must reach the caller, which cannot continue from an unrecorded response.
func (l *loop) refresh(ctx context.Context) (providerErr, recordErr error) {
	req := l.lastRequest
	req.Provider, req.Model = l.lastSent.Provider, l.lastSent.Model
	req.Effort, req.ServiceTier, req.CacheTTL = l.lastSent.Effort, l.lastSent.ServiceTier, l.lastSent.CacheTTL
	req.Fallback, req.Refresh = nil, true
	data, err := l.requestPayload(req)
	if err != nil {
		return nil, err
	}
	if err := l.emit(ModelRequest, data); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return err, nil
	}
	sent := l.spec.Clock.Now()
	resp, err := l.spec.Provider.Complete(ctx, req)
	if err != nil {
		return err, nil
	}
	resp.Refresh, resp.Items = true, nil
	l.addUsage(resp.Usage)
	if resp.Status == "failed" {
		providerErr = fmt.Errorf("cache refresh failed: %s", resp.Error)
	} else {
		l.lastRequestAt = sent
		refresh := cacheNext(req, sent, resp)
		l.cache.refresh = &refresh
	}
	return providerErr, l.emit(ModelResponse, RefreshResponse(resp))
}
