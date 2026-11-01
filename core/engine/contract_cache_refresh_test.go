package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type cacheClock struct {
	*testClock
	waits chan context.Context
}

func (c cacheClock) Wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	if d != cacheRefreshInterval {
		return c.testClock.Wait(ctx, d)
	}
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
	for _, mode := range []string{"capture", "gate", "review", "reject", "skip", "failed", "no ttl", "cancel"} {
		t.Run(mode, func(t *testing.T) { checkRoundCache(t, mode) })
	}
	t.Run("snapshot", checkCacheSnapshot)
	t.Run("tool failure and fresh main", checkToolCacheFailure)
	t.Run("merged tree wait", checkMergedCacheWait)
	for _, row := range []struct {
		model, mode string
		reads       int
	}{
		{"claude-opus-5-5", "hit", 24}, {"claude-haiku-5-5", "hit", 11},
		{"unlisted", "hit", 11}, {"claude-opus-5-5", "write", 1},
	} {
		t.Run(row.model+"-"+row.mode, func(t *testing.T) { checkTaskCacheCap(t, row.model, row.mode, row.reads) })
	}
	for _, mode := range []string{"error", "failed", "unanswered", "restart", "in flight", "paused", "adopted"} {
		t.Run(mode, func(t *testing.T) { checkTaskCacheState(t, mode) })
	}
	for _, mode := range []string{"round kept", "no ttl judgment", "tool kept"} {
		t.Run(mode, func(t *testing.T) { checkRoundCacheHistory(t, mode) })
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
			if mode == "cancel" {
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			}
			if mode == "skip" {
				return codex.Response{}, codex.ErrRefreshSkipped
			}
			r := codex.Response{Status: "incomplete", Usage: codex.Usage{Input: 11, CachedInput: 7, Output: 1, Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}, Items: []codex.Item{{Kind: "message", Text: "discard"}}}
			if mode == "failed" {
				r.Status = "failed"
			}
			return r, nil
		}
		r := goalFixedSubmit("fixed\n", strings.Contains(requestText(req), "# Round 2"))
		r.Provider, r.Model, r.Effort, r.ServiceTier, r.CacheTTL = "claude", "implementer", "high", "sent-tier", "5m"
		if mode == "no ttl" {
			r.CacheTTL = ""
		}
		return r, nil
	})
	f.e = New(f.deps)
	f.tick()
	want := awaitSignal(t, f.waitCtx, sent)
	awaitSignal(t, f.waitCtx, entered)
	f.tick()
	if mode == "no ttl" {
		f.clock.advance(time.Hour)
		close(release)
		f.done()
		checkCacheResult(t, f, false, waits)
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
	if mode != "cancel" && mode != "skip" {
		checkCacheResult(t, f, true, waits)
	}
}

type cacheStopLog struct {
	slog.Handler
	stopped chan string
}

func (l cacheStopLog) Handle(ctx context.Context, record slog.Record) error {
	if strings.HasPrefix(record.Message, "cache refresh stopped") {
		l.stopped <- record.Message
	}
	return l.Handler.Handle(ctx, record)
}

func newTaskCacheFixture(t *testing.T, model string) (*fixture, chan context.Context, chan codex.Request, chan string, chan struct{}) {
	f := newFixture(t, oneTask(), nil)
	waits, sent, stopped := make(chan context.Context, 64), make(chan codex.Request, 64), make(chan string, 16)
	f.deps.Clock = cacheClock{f.clock, waits}
	f.deps.Logger = slog.New(cacheStopLog{f.deps.Logger.Handler(), stopped})
	gateEntered := make(chan struct{}, 8)
	f.deps.Gate = cacheGate{func(ctx context.Context) { gateEntered <- struct{}{}; <-ctx.Done() }}
	respond := func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		r := goalFixedSubmit("fixed\n", strings.Contains(requestText(req), "# Round 2"))
		r.Provider, r.Model, r.Account, r.CacheTTL = "claude", model, "account-a", "5m"
		r.Usage = codex.Usage{Input: 10000, CachedInput: 10000, Output: 1, Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}
		if req.Refresh {
			r.Status, r.Items = "incomplete", nil
		}
		return r, nil
	}
	f.provider.set("t1/implementer", respond)
	f.provider.set("t1/"+model, respond)
	f.e = New(f.deps)
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "g1/t1")
	t.Cleanup(func() { f.e.cancelTaskCaches()() })
	return f, waits, sent, stopped, gateEntered
}

func runCacheEngine(t *testing.T, f *fixture) func() {
	ctx, cancel := context.WithCancel(f.ctx)
	done := make(chan error, 1)
	engine := f.e
	go func() { done <- engine.Run(ctx) }()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			err := awaitSignal(t, f.waitCtx, done)
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

func checkTaskCacheCap(t *testing.T, model, mode string, reads int) {
	t.Parallel()
	f, waits, sent, stopped, gateEntered := newTaskCacheFixture(t, model)
	if mode == "write" {
		f.provider.set("t1/"+model, func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			sent <- req
			return codex.Response{Status: "incomplete", Usage: codex.Usage{Input: 10000, CacheWrite5m: 10000, Known: codex.UsageKnown{Input: true, CacheWrite5m: true}}}, nil
		})
	}
	stop := runCacheEngine(t, f)
	defer stop()
	main := awaitSignal(t, f.waitCtx, sent)
	awaitSignal(t, f.waitCtx, gateEntered)
	worker := awaitSignal(t, f.waitCtx, waits)
	for n := 0; n < reads; n++ {
		f.clock.advance(cacheRefreshInterval)
		if req := awaitSignal(t, f.waitCtx, sent); !req.Refresh || !reflect.DeepEqual(req.Items, main.Items) {
			t.Fatalf("Refresh=%v items=%d want=%d n=%d logs=%s", req.Refresh, len(req.Items), len(main.Items), n, f.log.String())
		}
		if n+1 < reads {
			awaitSignal(t, f.waitCtx, waits)
		}
	}
	if got := awaitSignal(t, f.waitCtx, stopped); !strings.Contains(got, "cost cap") {
		t.Fatal(got)
	}
	awaitSignal(t, f.waitCtx, worker.Done())
	if len(sent) != 0 || len(waits) != 0 {
		t.Fatalf("Refresh scheduled beyond budget sent=%d waits=%d logs=%s", len(sent), len(waits), f.log.String())
	}
	run := runsAt(f.runs("t1"), "implement")[0]
	events, err := f.db.Events(f.waitCtx, run.ID)
	designOK(t, err)
	requests, err := RunRequests(events)
	designOK(t, err)
	if len(requests) != reads+1 || runUsage(t, f, run.ID).Input != (reads+1)*10000 {
		t.Fatalf("Refresh accounting requests=%d usage=%+v", len(requests), runUsage(t, f, run.ID))
	}
}

func checkTaskCacheState(t *testing.T, mode string) {
	t.Parallel()
	f, waits, sent, stopped, gateEntered := newTaskCacheFixture(t, "claude-opus-5-5")
	call := make(chan struct{})
	ticks := make(chan struct{}, 64)
	f.e.deps.AfterTick = func() { ticks <- struct{}{} }
	var held context.Context
	if mode == "error" || mode == "failed" || mode == "unanswered" || mode == "in flight" {
		f.provider.set("t1/claude-opus-5-5", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
			held = ctx
			sent <- req
			if mode == "unanswered" {
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			}
			if mode == "in flight" {
				select {
				case <-call:
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
			}
			if mode == "error" {
				return codex.Response{}, codex.ErrProviderUnavailable
			}
			r := codex.Response{Status: "incomplete", Usage: codex.Usage{Input: 10000, CachedInput: 10000, Known: codex.UsageKnown{Input: true, CachedInput: true}}}
			if mode == "failed" {
				r.Status = "failed"
			}
			return r, nil
		})
	}
	stop := runCacheEngine(t, f)
	awaitSignal(t, f.waitCtx, sent)
	awaitSignal(t, f.waitCtx, gateEntered)
	worker := awaitSignal(t, f.waitCtx, waits)
	f.clock.advance(cacheRefreshInterval)
	awaitSignal(t, f.waitCtx, sent)
	if mode == "in flight" {
		checkHeldCache(t, f, call, ticks, held, sent)
	}
	if mode != "error" && mode != "failed" && mode != "unanswered" {
		awaitSignal(t, f.waitCtx, waits)
	} else if mode != "unanswered" {
		awaitSignal(t, f.waitCtx, stopped)
	}
	if mode == "paused" {
		selectExecution(t, f, "task", "stop", "g1/t1")
		f.e.Wake()
		awaitSignal(t, f.waitCtx, worker.Done())
		for f.task("t1").Status != graph.Paused {
			awaitSignal(t, f.waitCtx, ticks)
		}
	}
	stop()
	for len(stopped) > 0 {
		<-stopped
	}
	f.e = New(f.deps)
	checkRestartedCache(t, f, mode, waits, sent, stopped, gateEntered)
	f.cancel()
	f.e.cancelTaskCaches()()
	f.waitJobs()
}

func checkRestartedCache(t *testing.T, f *fixture, mode string, waits chan context.Context, sent chan codex.Request, stopped chan string, gateEntered chan struct{}) {
	if mode == "adopted" {
		checkAdoptedCache(t, f)
		f.e.reset = true
	}
	if mode == "paused" && f.task("t1").Status != graph.Paused {
		t.Fatal("user stop did not pause Task", f.task("t1"))
	}
	f.tick()
	if mode == "restart" || mode == "adopted" || mode == "in flight" {
		if mode != "adopted" {
			awaitSignal(t, f.waitCtx, gateEntered)
		}
		awaitSignal(t, f.waitCtx, waits)
		f.clock.advance(cacheRefreshInterval)
		awaitSignal(t, f.waitCtx, sent)
		awaitSignal(t, f.waitCtx, waits)
		if mode == "restart" {
			checkTaskCacheTotal(t, f, waits, sent, stopped, 2)
		}
	} else {
		for n := 0; n < 10; n++ {
			f.e.Wake()
			f.tick()
		}
		f.clock.advance(time.Hour)
		if len(sent) != 0 {
			t.Fatal("failed/paused source restarted")
		}
		for len(waits) > 0 {
			if wait := <-waits; wait.Err() == nil {
				t.Fatal("failed/paused source scheduled a live wait")
			}
		}
	}
}

func checkHeldCache(t *testing.T, f *fixture, release chan struct{}, ticks chan struct{}, held context.Context, sent chan codex.Request) {
	for len(ticks) > 0 {
		<-ticks
	}
	f.e.mu.Lock()
	f.e.deps.Gate = scriptGate{}
	f.e.mu.Unlock()
	for n := 0; n < 5; n++ {
		goal := fmt.Sprintf("cache%d", n)
		addExecutionGoal(t, f, goal, []graph.Task{{ID: goal, Touches: []string{goal + ".txt"}}}, nil)
		selectExecution(t, f, "goal", "start", goal)
		f.e.Wake()
		for {
			awaitSignal(t, f.waitCtx, ticks)
			task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: goal, ID: goal})
			designOK(t, err)
			if task.Status == graph.Blocked {
				t.Fatalf("other task blocked: %+v logs=%s", task, f.log.String())
			}
			if task.Status == graph.Done {
				break
			}
		}
		if held.Err() != nil || len(sent) != 0 {
			t.Fatalf("held=%v sent=%d logs=%s", held.Err(), len(sent), f.log.String())
		}
	}
	close(release)
}

func checkTaskCacheTotal(t *testing.T, f *fixture, waits <-chan context.Context, sent <-chan codex.Request, stopped <-chan string, previous int) {
	for n := previous; n < 24; n++ {
		f.clock.advance(cacheRefreshInterval)
		awaitSignal(t, f.waitCtx, sent)
		if n+1 < 24 {
			awaitSignal(t, f.waitCtx, waits)
		}
	}
	if got := awaitSignal(t, f.waitCtx, stopped); !strings.Contains(got, "cost cap") {
		t.Fatal(got)
	}
	run := runsAt(f.runs("t1"), "implement")[0]
	if runUsage(t, f, run.ID).Input != 250000 {
		t.Fatalf("restart lost prior spend: %+v", runUsage(t, f, run.ID))
	}
}

func checkAdoptedCache(t *testing.T, f *fixture) {
	task := f.task("t1")
	a := f.e.newAttempt(task, nil)
	a.base = f.base
	a.capturedHead = f.treeHead(a.worktree)
	a.gitExpected = &taskGitState{Path: a.worktree, Branch: a.branch, Head: a.capturedHead}
	designOK(t, f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }))
	// A request-free implement must not hide the earlier source from either consumer.
	a.conversation, a.runID = &agent.Conversation{}, 1<<60
	basis, err := f.e.priorCache(f.ctx, a)
	designOK(t, err)
	if basis == nil || basis.Response.Usage.Input != 10000 {
		t.Fatal("adopted commit hid prior cache")
	}
}

func checkToolCacheFailure(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	waits, sent := make(chan context.Context, 32), make(chan codex.Request, 32)
	f.deps.Clock = cacheHistoryClock{cacheClock{f.clock, waits}}
	toolEntered, toolRelease := make(chan struct{}), make(chan struct{})
	reviewEntered, reviewRelease := make(chan struct{}, 2), make(chan struct{})
	f.deps.Git = &cacheSubmitGit{Git: f.git, hold: func(ctx context.Context) {
		close(toolEntered)
		select {
		case <-toolRelease:
		case <-ctx.Done():
		}
	}}
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		reviewEntered <- struct{}{}
		if n == 0 {
			select {
			case <-reviewRelease:
			case <-ctx.Done():
			}
			return rejectReview(), nil
		}
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		if req.Refresh {
			return codex.Response{}, codex.ErrProviderUnavailable
		}
		r := goalFixedSubmit("fixed\n", strings.Contains(requestText(req), "# Round 2"))
		r.Provider, r.Model, r.CacheTTL = "claude", "implementer", "5m"
		r.Usage = codex.Usage{Input: 10000, CachedInput: 10000, Known: codex.UsageKnown{Input: true, CachedInput: true}}
		return r, nil
	})
	f.e = New(f.deps)
	t.Cleanup(func() { f.e.cancelTaskCaches()() })
	f.tick()
	awaitSignal(t, f.waitCtx, sent)
	awaitSignal(t, f.waitCtx, toolEntered)
	for awaitSignal(t, f.waitCtx, waits).Err() != nil {
	}
	f.clock.advance(cacheRefreshInterval)
	if req := awaitSignal(t, f.waitCtx, sent); !req.Refresh {
		t.Fatal("tool did not Refresh")
	}
	close(toolRelease)
	awaitSignal(t, f.waitCtx, reviewEntered)
	for n := 0; n < 10; n++ {
		f.tick()
	}
	if len(f.e.taskCaches) != 0 {
		t.Fatal("Task worker retried failed tool Refresh")
	}
	f.clock.advance(cacheRefreshInterval)
	f.tick()
	if len(sent) != 0 {
		t.Fatal("failed tool source sent another Refresh")
	}
	close(reviewRelease)
	awaitSignal(t, f.waitCtx, reviewEntered)
	if req := awaitSignal(t, f.waitCtx, sent); req.Refresh {
		t.Fatal("no fresh main after review")
	}
	f.tick()
	for awaitSignal(t, f.waitCtx, waits).Err() != nil {
	}
	f.clock.advance(cacheRefreshInterval)
	if req := awaitSignal(t, f.waitCtx, sent); !req.Refresh {
		t.Fatal("fresh main did not reopen budget")
	}
	f.cancel()
	f.e.cancelTaskCaches()()
	f.waitJobs()
}

func checkCacheResult(t *testing.T, f *fixture, enabled bool, waits <-chan context.Context) {
	if !enabled {
		if f.provider.count("t1/implementer") != 1 || len(waits) != 0 {
			t.Fatal("scheduled a refresh for disabled provider")
		}
		return
	}
	run := runsAt(f.runs("t1"), "implement")[0]
	if runUsage(t, f, run.ID) != (store.Usage{Input: 16, CachedInput: 9, Output: 4}) {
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

func checkCacheSnapshot(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			at := f.clock.Now()
			id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Stage: "implement", Attempt: 1, Round: 1, StartedAt: at})
			if err != nil {
				t.Fatal(err)
			}
			appendEvent := func(kind string, value any) {
				data, err := json.Marshal(value)
				if err == nil {
					err = f.db.AppendEvent(f.ctx, id, kind, string(data), at)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			req := codex.Request{Provider: "configured", Model: "configured", Instructions: "contract", Items: []codex.Item{{Kind: "message", Role: "user", Text: "prefix"}}}
			appendEvent(agent.ModelRequest, req)
			appendEvent(agent.ModelResponse, codex.Response{Provider: provider, Model: "actual", Status: "completed"})
			later := req
			later.Refresh = true
			appendEvent(agent.ModelRequest, later)
			s, err := f.e.runCacheSnapshot(f.ctx, id, observedProvider{engine: f.e})
			if err != nil || s == nil {
				t.Fatalf("snapshot=%+v err=%v", s, err)
			}
			want := req
			want.Provider, want.Model, want.Refresh = provider, "actual", true
			if !reflect.DeepEqual(s.request, want) || s.at != at {
				t.Fatalf("snapshot request=%+v at=%s; want %+v at=%s", s.request, s.at, want, at)
			}
			f.e.startCache(f.ctx, s, at.Add(time.Hour))()
			if f.provider.requestCount() != 0 {
				t.Fatal("disabled snapshot sent a request")
			}
		})
	}
}

type cacheHistoryClock struct{ cacheClock }

func (c cacheHistoryClock) WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	wait, cancel := c.testClock.WithTimeout(ctx, d)
	if d == cacheRefreshInterval {
		c.waits <- ctx
	}
	return wait, cancel
}

type cacheSubmitGit struct {
	Git
	first atomic.Bool
	hold  func(context.Context)
}

func (g *cacheSubmitGit) SubmitTree(ctx context.Context, path, base string) (string, []string, error) {
	if !g.first.Swap(true) {
		g.hold(ctx)
	}
	return g.Git.SubmitTree(ctx, path, base)
}

func checkRoundCacheHistory(t *testing.T, mode string) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	waits := make(chan context.Context, 32)
	f.deps.Clock = cacheHistoryClock{cacheClock{f.clock, waits}}
	toolEntered, toolRelease := make(chan struct{}), make(chan struct{})
	reviewEntered, reviewRelease := make(chan struct{}), make(chan struct{})
	if mode == "tool kept" {
		f.deps.Git = &cacheSubmitGit{Git: f.git, hold: func(ctx context.Context) {
			close(toolEntered)
			select {
			case <-toolRelease:
			case <-ctx.Done():
			}
		}}
	}
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			close(reviewEntered)
			select {
			case <-reviewRelease:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			return rejectReview(), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		r := goalFixedSubmit("fixed\n", strings.Contains(requestText(req), "# Round 2"))
		r.Provider, r.Model, r.Account, r.CacheTTL = "codex", "implementer", "account-a", "5m"
		r.Usage = codex.Usage{Input: 10000, CachedInput: 9000, Output: 3, Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}
		if mode == "no ttl judgment" {
			r.CacheTTL = ""
			r.Usage.CachedInput = 0
		}
		if req.Refresh {
			r.Items, r.Status = nil, "incomplete"
		}
		return r, nil
	})
	f.e = New(f.deps)
	f.tick()
	if mode == "tool kept" {
		awaitSignal(t, f.waitCtx, toolEntered)
		advanceCacheRead(t, f, waits)
		close(toolRelease)
	}
	awaitSignal(t, f.waitCtx, reviewEntered)
	f.tick()
	if mode == "round kept" {
		advanceCacheRead(t, f, waits)
	}
	if mode == "no ttl judgment" {
		f.clock.advance(5*time.Minute + time.Second)
	} else {
		f.clock.advance(31 * time.Second)
	}
	close(reviewRelease)
	f.done()
	checkCacheHistoryRecords(t, f, mode)
}

func advanceCacheRead(t *testing.T, f *fixture, waits <-chan context.Context) {
	for awaitSignal(t, f.waitCtx, waits).Err() != nil {
	}
	f.clock.advance(cacheRefreshInterval)
	for awaitSignal(t, f.waitCtx, waits).Err() != nil {
	}
}

type cacheObservation struct {
	codex.Response
	Cache struct {
		Kept       bool
		Result     string
		GapSeconds int
	}
}

func checkCacheContinued(t *testing.T, record cacheObservation, mode string) {
	wantResult, wantKept := "hit_5_60", 9000
	if mode == "no ttl judgment" {
		wantResult, wantKept = "gap_5_60", 0
	}
	if record.Cache.Result != wantResult || record.Cache.Kept != (wantKept > 0) || record.Usage.CachedInput != wantKept || record.Cache.GapSeconds != 301 {
		t.Fatalf("next round record=%+v; want result=%s kept=%d gap=301", record, wantResult, wantKept)
	}
}

func checkCacheHistoryRecords(t *testing.T, f *fixture, mode string) {
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 2 {
		t.Fatalf("implement runs=%+v", runs)
	}
	refreshes, judged := 0, false
	for i, run := range runs {
		events, err := f.db.Events(f.waitCtx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Kind != agent.ModelResponse {
				continue
			}
			var record cacheObservation
			if err := json.Unmarshal([]byte(event.Payload), &record); err != nil {
				t.Fatal(err)
			}
			if record.Refresh {
				refreshes++
				if record.Usage.Input != 10000 || record.Cache.Result != "" {
					t.Fatalf("refresh record=%s", event.Payload)
				}
			} else if i == 1 {
				judged = true
				checkCacheContinued(t, record, mode)
				break
			}
		}
	}
	wantReads := 1
	if mode == "no ttl judgment" {
		wantReads = 0
	}
	if refreshes != wantReads || !judged {
		t.Fatalf("refreshes=%d want=%d; next response found=%v", refreshes, wantReads, judged)
	}
}

func finishCacheWait(t *testing.T, f *fixture, mode string, worker context.Context, waits <-chan context.Context) {
	switch mode {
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
	return codex.Response{Status: "incomplete", Usage: codex.Usage{Input: 11, CachedInput: 7, Output: 1, Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}}, nil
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
		defer func() { checked <- stage }()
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
		runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: f.goalID, ID: "t1"}, nil)
		if err != nil {
			t.Error(err)
			return
		}
		rows := runsAt(runs, "implement")
		if len(rows) == 0 || runUsage(t, f, rows[0].ID) != (store.Usage{Input: 16, CachedInput: 9, Output: 4}) {
			t.Errorf("%s entered before Refresh worker committed usage: %+v", stage, rows)
		}
	}
	f.deps.Logger = slog.New(cacheBoundaryLog{f.deps.Logger.Handler(), stopped, func(string) {}})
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
		if fix {
			check("implement")
		}
		r := goalFixedSubmit("fixed\n", fix)
		r.Provider, r.Model, r.CacheTTL = "claude", "implementer", "5m"
		if fix {
			r.CacheTTL = ""
			r.Provider = "codex"
		}
		return r, nil
	})
	f.e = New(f.deps)
	f.tick()
	awaitSignal(t, f.waitCtx, reviewEntered)
	f.tick()
	awaitSignal(t, f.waitCtx, waits)
	f.clock.advance(cacheRefreshInterval)
	awaitSignal(t, f.waitCtx, call.entered)
	close(reviewRelease)
	finished := make(chan struct{})
	go func() {
		f.done()
		if boundary == "merge" {
			check("merge")
		}
		close(finished)
	}()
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
	awaitSignal(t, f.waitCtx, finished)
	awaitSignal(t, f.waitCtx, call.returned)
	if got := awaitSignal(t, f.waitCtx, checked); got != boundary {
		t.Fatalf("first boundary = %s, want %s", got, boundary)
	}
}
