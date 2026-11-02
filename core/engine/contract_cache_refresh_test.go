package engine

import (
	"context"
	"encoding/json"
	"log/slog"
	"reflect"
	"strings"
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
	t.Run("no ttl judgment", checkRoundCacheHistory)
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

// Review and merge waits have no cache worker; only the next response's cache judgment is recorded.
func checkRoundCacheHistory(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	reviewEntered, reviewRelease := make(chan struct{}), make(chan struct{})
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
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		r := goalFixedSubmit("fixed\n", strings.Contains(requestText(req), "# Round 2"))
		r.Provider, r.Model, r.Account = "codex", "implementer", "account-a"
		r.Usage = codex.Usage{Input: 10000, Output: 3, Known: codex.UsageKnown{Input: true, Output: true}}
		return r, nil
	})
	f.e = New(f.deps)
	f.tick()
	awaitSignal(t, f.waitCtx, reviewEntered)
	f.tick()
	f.clock.advance(5*time.Minute + time.Second)
	close(reviewRelease)
	f.done()
	checkCacheHistoryRecords(t, f)
}

type cacheObservation struct {
	codex.Response
	Cache struct {
		Kept       bool
		Result     string
		GapSeconds int
	}
}

func checkCacheContinued(t *testing.T, record cacheObservation) {
	if record.Cache.Result != "gap_5_60" || record.Cache.Kept || record.Usage.CachedInput != 0 || record.Cache.GapSeconds != 301 {
		t.Fatalf("next round record=%+v; want result=gap_5_60 kept=0 gap=301", record)
	}
}

func checkCacheHistoryRecords(t *testing.T, f *fixture) {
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
			} else if i == 1 {
				judged = true
				checkCacheContinued(t, record)
				break
			}
		}
	}
	if refreshes != 0 || !judged {
		t.Fatalf("refreshes=%d want=0; next response found=%v", refreshes, judged)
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
