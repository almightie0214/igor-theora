package engine

import (
	"context"
	"encoding/json"
	"log/slog"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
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
	for _, mode := range []string{"capture", "gate", "review", "reject", "deadline", "skip", "failed", "codex", "enabled codex", "disabled claude", "toggle on", "cancel"} {
		t.Run(mode, func(t *testing.T) { checkRoundCache(t, mode) })
	}
	t.Run("snapshot", checkCacheSnapshot)
	for _, mode := range []string{"round kept", "disabled judgment", "tool kept after disable"} {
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
	enabled := mode == "enabled codex"
	if mode == "enabled codex" || mode == "disabled claude" || mode == "toggle on" {
		f.deps.KeepAlive = func(string) bool { return enabled }
	}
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
		if mode == "codex" || mode == "enabled codex" {
			r.Provider = "codex"
		}
		if mode == "toggle on" {
			enabled = true
		}
		return r, nil
	})
	f.e = New(f.deps)
	f.tick()
	want := awaitSignal(t, f.waitCtx, sent)
	awaitSignal(t, f.waitCtx, entered)
	if mode == "codex" || mode == "disabled claude" {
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
	if mode == "enabled codex" {
		want.Provider = "codex"
	}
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
		checkCacheResult(t, f, true, waits)
	}
}

func checkCacheResult(t *testing.T, f *fixture, enabled bool, waits <-chan context.Context) {
	if !enabled {
		if f.provider.count("t1/implementer") != 1 || len(waits) != 0 {
			t.Fatal("scheduled a refresh for disabled provider")
		}
		return
	}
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

func checkCacheSnapshot(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		t.Run(provider, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, oneTask(), nil)
			enabled, selected := true, ""
			f.e.deps.KeepAlive = func(id string) bool { selected = id; return enabled }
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
			later.Instructions = "unanswered"
			appendEvent(agent.ModelRequest, later)
			s, err := f.e.cacheSnapshot(f.ctx, &attemptState{runID: id, conversation: &agent.Conversation{}})
			if err != nil || s == nil {
				t.Fatalf("snapshot=%+v err=%v", s, err)
			}
			if selected != "" {
				t.Fatal("snapshot consulted keep-alive policy")
			}
			want := req
			want.Provider, want.Model, want.Refresh = provider, "actual", true
			if !reflect.DeepEqual(s.request, want) || s.at != at {
				t.Fatalf("snapshot request=%+v at=%s; want %+v at=%s", s.request, s.at, want, at)
			}
			enabled = false
			f.e.startCache(f.ctx, s)()
			if selected != provider {
				t.Fatalf("start checked %q instead of response provider %q", selected, provider)
			}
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
	var enabled atomic.Bool
	enabled.Store(mode != "disabled judgment")
	f.deps.KeepAlive = func(string) bool { return enabled.Load() }
	waits := make(chan context.Context, 32)
	f.deps.Clock = cacheHistoryClock{cacheClock{f.clock, waits}}
	toolEntered, toolRelease := make(chan struct{}), make(chan struct{})
	reviewEntered, reviewRelease := make(chan struct{}), make(chan struct{})
	if mode == "tool kept after disable" {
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
		r.Provider, r.Model, r.Account = "codex", "implementer", "account-a"
		r.Usage = codex.Usage{Input: 10000, CachedInput: 9000, Output: 3}
		if mode == "disabled judgment" {
			r.Usage.CachedInput = 0
		}
		if req.Refresh {
			r.Items, r.Status = nil, "incomplete"
		}
		return r, nil
	})
	f.e = New(f.deps)
	f.tick()
	if mode == "tool kept after disable" {
		awaitSignal(t, f.waitCtx, toolEntered)
		advanceCacheRead(t, f, waits)
		enabled.Store(false)
		close(toolRelease)
	}
	awaitSignal(t, f.waitCtx, reviewEntered)
	if mode == "round kept" {
		advanceCacheRead(t, f, waits)
		enabled.Store(false)
	}
	if mode == "disabled judgment" {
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
		Add        map[string]int
		Result     string
		GapSeconds int
	}
}

func checkCacheContinued(t *testing.T, record cacheObservation, mode string) {
	wantResult, wantKept := "hit_5_60", 9000
	if mode == "disabled judgment" {
		wantResult, wantKept = "gap_5_60", 0
	}
	if record.Cache.Result != wantResult || record.Cache.Add["ka_kept_tokens"] != wantKept || record.Cache.GapSeconds != 301 {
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
				if record.Cache.Add["ka_reads"] != 1 || record.Cache.Add["ka_input"] != 10000 || record.Cache.Result != "" {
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
	if mode == "disabled judgment" {
		wantReads = 0
	}
	if refreshes != wantReads || !judged {
		t.Fatalf("refreshes=%d want=%d; next response found=%v", refreshes, wantReads, judged)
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
