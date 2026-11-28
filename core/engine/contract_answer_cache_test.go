package engine

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

func caseAnswerCache(t *testing.T) {
	t.Run("no ttl", checkAnswerCacheNoTTL)
}

type answerCacheClock struct{ *testClock }

func (c answerCacheClock) WithTimeout(ctx context.Context, duration time.Duration) (context.Context, context.CancelFunc) {
	// Keep the tool-owned Refresh out of the way until the human wait owns the run.
	if duration == cacheRefreshInterval {
		return context.WithCancel(ctx)
	}
	return c.testClock.WithTimeout(ctx, duration)
}

func newAnswerCacheFixture(t *testing.T) (*fixture, chan context.Context, chan codex.Request) {
	f := newFixture(t, oneTask(), nil)
	waits, sent := make(chan context.Context, 32), make(chan codex.Request, 32)
	entered := make(chan struct{}, 10)
	f.deps.Clock = answerCacheClock{f.clock}
	f.deps.Roles.Implementer.Provider = "claude"
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		r := response(toolCall("wait_answer", map[string]any{}))
		if req.Refresh {
			r.Items, r.Status = nil, "incomplete"
		} else if err := seedHumanQuestion(f, req.RunID); err != nil {
			return codex.Response{}, err
		}
		return answerCacheResponse(req, r), nil
	})
	f.e = New(f.deps)
	f.e.afterAnswerJoin = func() { entered <- struct{}{} }
	f.tick()
	if got := awaitSignal(t, f.waitCtx, sent); got.Refresh {
		t.Fatal("initial request is a Refresh")
	}
	awaitSignal(t, f.waitCtx, entered)
	f.clock.advance(20 * time.Minute)
	awaitAttempt(f, f.e.active[taskKey{"G-1", "T-1"}])
	f.e.deps.Clock = cacheClock{f.clock, waits}
	f.tick()
	if task := f.task("T-1"); task.Status != graph.Paused || task.PauseReason != graph.AnswerWait {
		t.Fatal("wait did not release its slot", task)
	}
	if f.e.readWorkersActive() {
		t.Fatal("human-wait cache worker blocks engine replacement")
	}
	return f, waits, sent
}

func answerCacheResponse(req codex.Request, r codex.Response) codex.Response {
	r.Provider, r.Model, r.Account = "claude", req.Model, "account-a"
	r.Usage = codex.Usage{Input: 10000, CachedInput: 9000, Output: 3, Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}
	if req.Refresh {
		r.Usage.CachedInput = 10000
	}
	return r
}

func checkAnswerCacheNoTTL(t *testing.T) { synctest.Test(t, bubblecheckAnswerCacheNoTTL) }

func bubblecheckAnswerCacheNoTTL(t *testing.T) {
	f, waits, sent := newAnswerCacheFixture(t)
	f.clock.advance(time.Hour)
	f.tick()
	if len(waits) != 0 || len(sent) != 0 {
		t.Fatal("provider without TTL started a human-wait worker")
	}
}
