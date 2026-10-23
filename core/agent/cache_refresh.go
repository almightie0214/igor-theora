package agent

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const cacheRefreshInterval = 4*time.Minute + 30*time.Second

// Only the worker writes events during an implementer call; join it before
// recording the tool result or continuing the conversation.
func (l *loop) keepCache(ctx context.Context) func() error {
	if !writerRole(l.spec.Role) || ctx.Err() != nil {
		return func() error { return nil }
	}
	enabled := l.lastTarget.Provider == "claude"
	if l.spec.KeepAlive != nil {
		enabled = l.spec.KeepAlive(l.lastTarget.Provider)
	}
	if !enabled {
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
		// A refresh changed cache lifetime without changing the main prefix.
		// The next main response starts a new judgment basis instead.
		l.cache.used = false
	}
	return providerErr, l.emit(ModelResponse, resp)
}
