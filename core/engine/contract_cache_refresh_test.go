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
	"github.com/almightie0214/igor-theora/core/gitops"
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

func caseRoundCache(t *testing.T) {
	t.Run("snapshot", checkCacheSnapshot)
	for _, mode := range []string{"no ttl judgment", "tool kept"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) { checkRoundCacheHistory(t, mode) }))
	}
}

func checkCacheSnapshot(t *testing.T) {
	for _, provider := range []string{"claude", "codex"} {
		for _, mode := range []string{"pending", "sent", "other provider", "other model", "other account", "zero input"} {
			t.Run(provider+"/"+mode, parallelFixtureBubble(func(t *testing.T) { checkCacheSnapshotMode(t, provider, mode) }))
		}
	}
}

func checkCacheSnapshotMode(t *testing.T, provider, mode string) {
	f := newFixture(t, oneTask(), nil)
	at := f.clock.Now()
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Stage: "implement", Attempt: 1, Round: 1, StartedAt: at})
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
	resp := codex.Response{Provider: provider, Model: "actual", Account: "account-a", Status: "completed", CacheTTL: "5m", Usage: codex.Usage{Input: 10000, CachedInput: 9000}}
	appendEvent(agent.ModelResponse, resp)
	sent := at.Add(cacheRefreshInterval)
	at = at.Add(8 * time.Minute) // The busy request delayed persistence, not sending.
	later := req
	later.Refresh = true
	appendEvent(agent.ModelRequest, later)
	if mode != "pending" {
		appendEvent(agent.ModelResponse, agent.RefreshResponse(snapshotRefreshResponse(resp, mode), sent))
	}
	s, err := f.e.runCacheSnapshot(f.ctx, id, observedProvider{engine: f.e})
	if err != nil || s == nil {
		t.Fatalf("snapshot=%+v err=%v", s, err)
	}
	want := req
	want.Provider, want.Model, want.Refresh, want.CacheTTL = provider, "actual", true, "5m"
	if !reflect.DeepEqual(s.request, want) || s.at != f.clock.Now() {
		t.Fatalf("snapshot request=%+v at=%s; want %+v", s.request, s.at, want)
	}
	r, w, _ := codex.CacheRates(provider, "actual")
	wantSpent, wantAt, wantPending := float64(0), time.Time{}, mode == "pending"
	switch mode {
	case "pending":
		wantSpent = w * 10000
	case "sent":
		wantSpent, wantAt = 9000*r+1000, sent
	case "zero input":
		wantSpent, wantAt = w*10000, sent
	}
	if s.spent != wantSpent || s.basis.RefreshAt != wantAt || s.pending != wantPending {
		t.Fatalf("snapshot spent=%v RefreshAt=%s pending=%v; want %v %s %v", s.spent, s.basis.RefreshAt, s.pending, wantSpent, wantAt, wantPending)
	}
	if mode == "pending" {
		f.clock.advance(8 * time.Minute)
		f.e.startCache(f.ctx, s, at.Add(time.Hour))()
		if f.provider.requestCount() != 0 {
			t.Fatal("pending snapshot sent a request")
		}
	}
}

func snapshotRefreshResponse(resp codex.Response, mode string) codex.Response {
	resp.Refresh, resp.Status = true, "incomplete"
	switch mode {
	case "other provider":
		resp.Provider = "other"
	case "other model":
		resp.Model = "other"
	case "other account":
		resp.Account = "other"
	case "zero input":
		resp.Usage = codex.Usage{}
	}
	return resp
}

// Review and merge waits have no cache worker; a tool wait keeps the cache through the agent's own Refresh.
func checkRoundCacheHistory(t *testing.T, mode string) {

	f := newFixture(t, oneTask(), nil)
	waits := make(chan context.Context, 32)
	f.deps.Clock = cacheHistoryClock{cacheClock{f.clock, waits}}
	toolEntered, toolRelease := make(chan struct{}), make(chan struct{})
	reviewEntered, reviewRelease := make(chan struct{}), make(chan struct{})
	var submitGit *cacheSubmitGit
	if mode == "tool kept" {
		submitGit = &cacheSubmitGit{Git: f.git, hold: func(ctx context.Context) {
			close(toolEntered)
			select {
			case <-toolRelease:
			case <-ctx.Done():
			}
		}}
		f.deps.Git = submitGit
	}
	f.provider.set("T-1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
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
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if submitGit != nil && !req.Refresh {
			submitGit.armed.Store(true)
		}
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
	if mode == "no ttl judgment" {
		f.clock.advance(5*time.Minute + time.Second)
	} else {
		f.clock.advance(31 * time.Second)
	}
	close(reviewRelease)
	f.done()
	checkCacheHistoryRecords(t, f, mode)
}

type cacheHistoryClock struct{ cacheClock }

func (c cacheHistoryClock) WithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	wait, cancel := c.testClock.WithTimeout(ctx, d)
	if d == cacheRefreshInterval {
		c.waits <- ctx
	}
	return wait, cancel
}

func advanceCacheRead(t *testing.T, f *fixture, waits <-chan context.Context) {
	for awaitSignal(t, f.waitCtx, waits).Err() != nil {
	}
	f.clock.advance(cacheRefreshInterval)
	for awaitSignal(t, f.waitCtx, waits).Err() != nil {
	}
}

type cacheSubmitGit struct {
	Git
	armed atomic.Bool
	first atomic.Bool
	hold  func(context.Context)
}

func (g *cacheSubmitGit) SubmitTree(ctx context.Context, path, base string) (string, []string, error) {
	if g.armed.Load() && !g.first.Swap(true) {
		g.hold(ctx)
	}
	return g.Git.SubmitTree(ctx, path, base)
}

type cacheObservation struct {
	codex.Response
	Sent  time.Time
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
	runs := runsAt(f.runs("T-1"), "implement")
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
