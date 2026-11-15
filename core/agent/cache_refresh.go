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

// Implementer workers record immediately; other roles may write tool notes, so
// their workers buffer results until joined, before the tool result is recorded.
// Without a sink, transmissions cannot be accounted for and must not be sent.
func (l *loop) keepCache(ctx context.Context) func() error {
	if !writerRole(l.spec.Role) {
		stop := l.keepBusyCache(ctx)
		return func() error { return stop()(nil) }
	}
	if ctx.Err() != nil || l.lastSent.CacheTTL == "" || l.spec.Sink == nil {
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
	budget, err := refreshSpend(l.requests.events, l.lastSent)
	if err != nil || budget.stopped() {
		return false, err
	}
	if !budget.allowed() {
		return false, l.emit(Note, budget.note(l.spec.RunID))
	}
	return true, nil
}

type refreshBudget struct {
	target                              codex.TargetAccount
	read, write, input, spent, reserved float64
	refreshes                           int
	pending, failed                     bool
}

func newRefreshBudget(resp codex.Response) refreshBudget {
	r, w, _ := codex.CacheRates(resp.Provider, resp.Model)
	return refreshBudget{target: resp.Target(), read: r, write: w, input: float64(resp.Usage.Input)}
}

func (b *refreshBudget) request() {
	b.failed = b.failed || b.pending
	b.reserved = b.write * b.input
	b.spent += b.reserved
	b.refreshes++
	b.pending = true
}

func (b *refreshBudget) response(resp codex.Response) {
	b.spent -= b.reserved
	b.pending = false
	if resp.Target() != b.target {
		return
	}
	if resp.Usage.Input > 0 {
		u := resp.Usage
		cached, written := float64(u.CachedInput), float64(u.CacheWrite5m+u.CacheWrite1h)
		b.spent += cached*b.read + written*b.write + float64(u.Input) - cached - written
		b.input = float64(u.Input)
	} else {
		b.spent += b.reserved
	}
	b.failed = b.failed || resp.Status == "failed"
}

func (b refreshBudget) stopped() bool { return b.failed || b.pending }
func (b refreshBudget) allowed() bool {
	return b.input > 0 && b.spent+b.read*b.input <= (b.write-b.read)*b.input+1e-9
}
func (b refreshBudget) note(run string) map[string]any {
	return map[string]any{"message": "cache refresh stopped: cost cap", "run": run, "refreshes": b.refreshes, "spent": b.spent, "budget": (b.write - b.read) * b.input}
}

func refreshSpend(events []EventRecord, target codex.Response) (refreshBudget, error) {
	b := newRefreshBudget(target)
	for _, event := range events {
		switch event.Kind {
		case ModelRequest:
			var req codex.Request
			if err := json.Unmarshal([]byte(event.Payload), &req); err != nil {
				return b, err
			}
			if !req.Refresh && !CheckpointRequest(req) {
				b = newRefreshBudget(target)
			} else if req.Refresh {
				b.request()
			}
		case ModelResponse:
			var resp codex.Response
			if err := json.Unmarshal([]byte(event.Payload), &resp); err != nil {
				return b, err
			}
			if b.pending && resp.Refresh {
				b.response(resp)
			}
		}
	}
	return b, nil
}

func refreshRequest(req codex.Request, target codex.Response) codex.Request {
	req.Provider, req.Model = target.Provider, target.Model
	req.Effort, req.ServiceTier, req.CacheTTL = target.Effort, target.ServiceTier, target.CacheTTL
	req.Fallback, req.Refresh = nil, true
	return req
}

func (l *loop) applyRefresh(req codex.Request, sent time.Time, resp codex.Response) {
	if resp.Status == "failed" || resp.Target() != l.refreshTarget().Target() {
		return
	}
	l.lastRequestAt = sent
	refresh := cacheNext(req, sent, resp)
	l.cache.refresh = &refresh
}

// Distinguish a failed event write from ordinary cancellation of a tool or join.
// Both can arrive as internal_error, but only recording must take precedence.
type recordingError struct{ cause error }

func (e recordingError) Error() string { return e.cause.Error() }
func (e recordingError) Unwrap() error { return e.cause }

// Never wrap a request failure in a recording failure: request retries window
// errors found anywhere in the chain, even when recording has already failed.
func recordingFailure(recordErr, requestErr error) error {
	if requestErr == nil {
		return recordErr
	}
	return fmt.Errorf("%w (request error: %v)", recordErr, requestErr)
}

type busyRefresh struct {
	request  codex.Request
	sent     time.Time
	response codex.Response
	err      error
}

type busyRefreshes struct {
	calls []busyRefresh
	note  map[string]any
	err   error
}

func (l *loop) refreshTarget() codex.Response {
	if l.lastSent.Status == "" && l.spec.PriorCache != nil {
		return l.spec.PriorCache.Response
	}
	return l.lastSent
}

// The worker owns only transmissions and private results. It must not read
// requestLog while the main flow writes stream or tool notes. The caller joins
// before recording results, after the main response or before the tool result.
func (l *loop) keepBusyCache(ctx context.Context) func() func(error) error {
	target := l.refreshTarget()
	if target.CacheTTL == "" || l.spec.Sink == nil || ctx.Err() != nil {
		return func() func(error) error { return func(err error) error { return err } }
	}
	req := refreshRequest(l.lastRequest, target)
	budget, err := refreshSpend(l.requests.events, target)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan busyRefreshes, 1)
	at := l.lastRequestAt
	go func() {
		if err != nil {
			done <- busyRefreshes{err: err}
			return
		}
		done <- l.busyRefreshLoop(ctx, req, at, budget)
	}()
	return func() func(error) error {
		cancel()
		results := <-done
		return func(err error) error {
			if recordErr := l.recordBusyRefreshes(results); recordErr != nil {
				return recordingFailure(recordErr, err)
			}
			return err
		}
	}
}

func (l *loop) busyRefreshLoop(ctx context.Context, req codex.Request, at time.Time, budget refreshBudget) busyRefreshes {
	results := busyRefreshes{}
	for !budget.stopped() {
		wait, stop := l.spec.Clock.WithTimeout(ctx, at.Add(cacheRefreshInterval).Sub(l.spec.Clock.Now()))
		<-wait.Done()
		stop()
		if ctx.Err() != nil {
			break
		}
		if !budget.allowed() {
			results.note = budget.note(l.spec.RunID)
			break
		}
		at = l.spec.Clock.Now()
		resp, err := l.spec.Provider.Complete(ctx, req)
		results.calls = append(results.calls, busyRefresh{request: req, sent: at, response: resp, err: err})
		budget.request()
		if err != nil {
			break
		}
		budget.response(resp)
		if resp.Status == "failed" {
			break
		}
	}
	return results
}

func (l *loop) recordBusyRefreshes(results busyRefreshes) error {
	if results.err != nil {
		return results.err
	}
	for _, call := range results.calls {
		data, err := l.requestPayload(call.request)
		if err != nil {
			return err
		}
		if err := l.emit(ModelRequest, data); err != nil {
			return err
		}
		providerErr := call.err
		if providerErr == nil {
			resp := call.response
			resp.Refresh, resp.Items = true, nil
			l.addUsage(resp.Usage)
			l.applyRefresh(call.request, call.sent, resp)
			if err := l.emit(ModelResponse, RefreshResponse(resp, call.sent)); err != nil {
				return err
			}
			if resp.Status == "failed" {
				providerErr = fmt.Errorf("cache refresh failed: %s", resp.Error)
			}
		}
		if providerErr != nil && !errors.Is(providerErr, codex.ErrRefreshSkipped) {
			if err := l.emit(Note, map[string]string{"cache_refresh_error": providerErr.Error()}); err != nil {
				return err
			}
		}
	}
	if results.note != nil {
		return l.emit(Note, results.note)
	}
	return nil
}

// Provider failures end keep-alive without ending the run; recording failures
// must reach the caller, which cannot continue from an unrecorded response.
func (l *loop) refresh(ctx context.Context) (providerErr, recordErr error) {
	req := refreshRequest(l.lastRequest, l.lastSent)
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
		l.applyRefresh(req, sent, resp)
	}
	return providerErr, l.emit(ModelResponse, RefreshResponse(resp, sent))
}
