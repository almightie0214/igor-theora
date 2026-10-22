package engine

import (
	"context"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type cacheClock struct {
	*testClock
	waits chan context.Context
}

func (c cacheClock) Wait(ctx context.Context, d time.Duration) error {
	wait, cancel := c.WithTimeout(ctx, d)
	defer cancel()
	c.waits <- ctx
	<-wait.Done()
	return ctx.Err()
}

type cacheGit struct {
	Git
	hold func(context.Context)
}

func (g cacheGit) Capture(ctx context.Context, path string, msg gitops.Message) (string, error) {
	g.hold(ctx)
	return g.Git.Capture(ctx, path, msg)
}

type cacheGate struct{ hold func(context.Context) }

func (g cacheGate) Run(ctx context.Context, path string, commands [][]string, opts gate.Options) (gate.Report, error) {
	g.hold(ctx)
	return (scriptGate{}).Run(ctx, path, commands, opts)
}

func caseRoundCache(t *testing.T) {
	for _, mode := range []string{"capture", "gate", "review", "reject", "deadline", "skip", "failed", "codex", "cancel"} {
		t.Run(mode, func(t *testing.T) { checkRoundCache(t, mode) })
	}
	for _, boundary := range []string{"implement", "merge"} {
		t.Run("join-"+boundary, func(t *testing.T) { checkCacheJoin(t, boundary) })
	}
}

func checkRoundCache(t *testing.T, mode string) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	waits, sent := make(chan context.Context, 8), make(chan codex.Request, 8)
	f.deps.Clock = cacheClock{f.clock, waits}
	entered, release := make(chan struct{}, 1), make(chan struct{})
	hold := func(ctx context.Context) {
		entered <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
		}
	}
	if mode == "capture" {
		f.deps.Git = cacheGit{f.git, hold}
	}
	if mode == "gate" {
		f.deps.Gate = cacheGate{hold}
	}
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if mode != "capture" && mode != "gate" && n == 0 {
			hold(ctx)
		}
		if mode == "reject" && n == 0 {
			return rejectReview(), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		if req.Refresh {
			if mode == "deadline" || mode == "cancel" {
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			}
			if mode == "skip" {
				return codex.Response{}, codex.ErrRefreshSkipped
			}
			r := codex.Response{Status: "incomplete", Usage: codex.Usage{Input: 11, CachedInput: 7, Output: 1}, Items: []codex.Item{{Kind: "message", Text: "discard"}}}
			if mode == "failed" {
				r.Status = "failed"
			}
			return r, nil
		}
		r := goalFixedSubmit("fixed\n", strings.Contains(requestText(req), "# Round 2"))
		r.Provider, r.Model, r.Effort, r.ServiceTier, r.CacheTTL = "claude", "implementer", "high", "sent-tier", "5m"
		if mode == "codex" {
			r.Provider = "codex"
		}
		return r, nil
	})
	f.e = New(f.deps)
	f.tick()
	want := awaitSignal(t, f.waitCtx, sent)
	awaitSignal(t, f.waitCtx, entered)
	if mode == "codex" {
		f.clock.advance(time.Hour)
		close(release)
		f.done()
		if f.provider.count("t1/implementer") != 1 {
			t.Fatal("refreshed codex")
		}
		return
	}
	worker := awaitSignal(t, f.waitCtx, waits)
	f.clock.advance(4*time.Minute + 30*time.Second)
	got := awaitSignal(t, f.waitCtx, sent)
	want.Provider, want.Model, want.Effort, want.ServiceTier, want.CacheTTL, want.Refresh, want.Fallback = "claude", "implementer", "high", "sent-tier", "5m", true, nil
	want.Observer, want.ContextTokens, want.NeedsWindow = nil, 0, 0
	if !reflect.DeepEqual(got, want) {
		t.Fatal("refresh differs from sent snapshot")
	}
	finishCacheWait(t, f, mode, worker, waits)
	close(release)
	if mode == "cancel" {
		f.waitJobs()
	} else {
		f.done()
	}
	awaitSignal(t, f.waitCtx, worker.Done())
	f.clock.advance(time.Hour)
	if mode != "deadline" && mode != "cancel" && mode != "skip" {
		run := runsAt(f.runs("t1"), "implement")[0]
		if run.Usage != (store.Usage{Input: 16, CachedInput: 9, Output: 4}) {
			t.Fatalf("refresh usage: %+v", run)
		}
		events, err := f.db.Events(f.waitCtx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		requests, err := RunRequests(events)
		if err != nil || len(requests) != 2 || !requests[1].Refresh {
			t.Fatalf("fixed-run requests: %+v %v", requests, err)
		}
	}
}

func finishCacheWait(t *testing.T, f *fixture, mode string, worker context.Context, waits <-chan context.Context) {
	switch mode {
	case "deadline":
		f.clock.advance(time.Hour - cacheRefreshInterval)
		awaitSignal(t, f.waitCtx, worker.Done())
	case "cancel":
		f.cancel()
	case "skip", "failed":
		awaitSignal(t, f.waitCtx, worker.Done())
	default:
		awaitSignal(t, f.waitCtx, waits)
	}
}

// The response can finish after cancellation; its cost must be committed before the next stage can consume the conversation.
type cacheCall struct {
	entered, canceled, release, returned chan struct{}
}

func newCacheCall(t *testing.T) *cacheCall {
	c := &cacheCall{make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})}
	t.Cleanup(func() {
		select {
		case <-c.release:
		default:
			close(c.release)
		}
	})
	return c
}

func (c *cacheCall) complete(ctx context.Context) (codex.Response, error) {
	close(c.entered)
	<-ctx.Done()
	close(c.canceled)
	<-c.release
	defer close(c.returned)
	return codex.Response{Status: "incomplete", Usage: codex.Usage{Input: 11, CachedInput: 7, Output: 1}}, nil
}

type cacheBoundaryLog struct {
	slog.Handler
	stopped chan struct{}
	check   func(string)
}

func (l cacheBoundaryLog) Handle(ctx context.Context, record slog.Record) error {
	if record.Message == "cache refresh stopped" {
		defer close(l.stopped)
	}
	if record.Message == "stage started" {
		record.Attrs(func(attr slog.Attr) bool {
			if attr.Key == "stage" {
				l.check(attr.Value.String())
			}
			return true
		})
	}
	return l.Handler.Handle(ctx, record)
}

func checkCacheJoin(t *testing.T, boundary string) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	call := newCacheCall(t)
	waits := make(chan context.Context, 8)
	f.deps.Clock = cacheClock{f.clock, waits}
	reviewEntered, reviewRelease := make(chan struct{}), make(chan struct{})
	checked, stopped := make(chan string, 4), make(chan struct{})
	check := func(stage string) {
		select {
		case <-call.returned:
		default:
			t.Errorf("%s entered before the in-flight Refresh returned", stage)
		}
		select {
		case <-stopped:
		default:
			t.Errorf("%s entered before Refresh worker stopped", stage)
		}
		run := runsAt(f.runs("t1"), "implement")[0]
		if run.Usage != (store.Usage{Input: 16, CachedInput: 9, Output: 4}) {
			t.Errorf("%s entered before Refresh worker committed usage: %+v", stage, run.Usage)
		}
		checked <- stage
	}
	f.deps.Logger = slog.New(cacheBoundaryLog{f.deps.Logger.Handler(), stopped, func(stage string) {
		if stage != "implement" && stage != "merge" {
			return
		}
		select {
		case <-call.entered:
			check(stage)
		default:
		}
	}})
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(reviewEntered)
			select {
			case <-reviewRelease:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			if boundary == "implement" {
				return rejectReview(), nil
			}
		}
		return passPacketReview(req), nil
	})
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		if req.Refresh {
			return call.complete(ctx)
		}
		fix := strings.Contains(requestText(req), "# Round 2")
		r := goalFixedSubmit("fixed\n", fix)
		r.Provider, r.Model = "claude", "implementer"
		if fix {
			r.Provider = "codex"
		}
		return r, nil
	})
	f.e = New(f.deps)
	f.tick()
	awaitSignal(t, f.waitCtx, reviewEntered)
	awaitSignal(t, f.waitCtx, waits)
	f.clock.advance(cacheRefreshInterval)
	awaitSignal(t, f.waitCtx, call.entered)
	close(reviewRelease)
	select {
	case <-call.canceled:
	case stage := <-checked:
		t.Fatalf("%s entered before the in-flight Refresh was canceled", stage)
	case <-f.waitCtx.Done():
		t.Fatal("Refresh cancellation did not arrive before the test deadline")
	}
	select {
	case stage := <-checked:
		checked <- stage
		t.Errorf("%s crossed round boundary while Refresh cleanup was held", stage)
	default:
	}
	close(call.release)
	f.done()
	awaitSignal(t, f.waitCtx, call.returned)
	if got := awaitSignal(t, f.waitCtx, checked); got != boundary {
		t.Fatalf("first boundary = %s, want %s", got, boundary)
	}
}
