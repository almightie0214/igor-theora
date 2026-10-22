package agent

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

const cacheRefreshInterval = 4*time.Minute + 30*time.Second

// Only the worker writes events during an implementer call; join it before
// recording the tool result or continuing the conversation.
func (l *loop) keepCache(ctx context.Context) func() {
	if !writerRole(l.spec.Role) || l.lastTarget.Provider != "claude" || ctx.Err() != nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			wait, stop := l.spec.Clock.WithTimeout(ctx, l.lastRequestAt.Add(cacheRefreshInterval).Sub(l.spec.Clock.Now()))
			<-wait.Done()
			stop()
			if ctx.Err() != nil {
				return
			}
			if err := l.refresh(ctx); err != nil {
				if noteErr := l.emit(Note, map[string]string{"cache_refresh_error": err.Error()}); noteErr != nil {
					logger := l.spec.Logger
					if logger == nil {
						logger = slog.Default()
					}
					logger.Warn("record cache refresh error", "run", l.spec.RunID, "stage", l.spec.Role, "error", noteErr)
				}
				return
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (l *loop) refresh(ctx context.Context) error {
	req := l.lastRequest
	req.Provider, req.Model = l.lastSent.Provider, l.lastSent.Model
	req.Effort, req.ServiceTier, req.CacheTTL = l.lastSent.Effort, l.lastSent.ServiceTier, l.lastSent.CacheTTL
	req.Fallback, req.Refresh = nil, true
	data, err := l.requestPayload(req)
	if err != nil {
		return err
	}
	if err := l.emit(ModelRequest, data); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	sent := l.spec.Clock.Now()
	resp, err := l.spec.Provider.Complete(ctx, req)
	if err != nil {
		return err
	}
	resp.Refresh, resp.Items = true, nil
	l.addUsage(resp.Usage)
	if resp.Status != "failed" {
		l.lastRequestAt = sent
		// A refresh changed cache lifetime without changing the main prefix.
		// The next main response starts a new judgment basis instead.
		l.cache.used = false
	}
	if err := l.emit(ModelResponse, resp); err != nil {
		return err
	}
	if resp.Status == "failed" {
		return fmt.Errorf("cache refresh failed: %s", resp.Error)
	}
	return nil
}
