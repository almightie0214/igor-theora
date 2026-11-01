package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func caseAnswerCache(t *testing.T) {
	t.Run("answer joins before continuation", checkAnswerCacheJoin)
	t.Run("no ttl", checkAnswerCacheNoTTL)
	t.Run("line grant continuation", checkAnswerLineCache)
	for _, mode := range []string{"cost cap", "closed", "paused", "engine stop"} {
		t.Run(mode, func(t *testing.T) { checkAnswerCacheEnd(t, mode) })
	}
}

type answerCacheClock struct{ *testClock }

func (c answerCacheClock) WithTimeout(ctx context.Context, duration time.Duration) (context.Context, context.CancelFunc) {
	// Observe the Task worker independently of tool-owned refreshes before expiry.
	if duration == cacheRefreshInterval {
		return context.WithCancel(ctx)
	}
	return c.testClock.WithTimeout(ctx, duration)
}

func newAnswerCacheFixture(t *testing.T, ttl string) (*fixture, chan context.Context, chan codex.Request) {
	f := newFixture(t, oneTask(), nil)
	waits, sent := make(chan context.Context, 32), make(chan codex.Request, 32)
	entered := make(chan struct{}, 10)
	f.deps.Clock = answerCacheClock{f.clock}
	f.deps.Roles.Implementer.Provider = "claude"
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		r := response(toolCall("wait_answer", map[string]any{}))
		if req.Refresh {
			r.Items, r.Status = nil, "incomplete"
		} else if err := seedHumanQuestion(f, req.RunID); err != nil {
			return codex.Response{}, err
		}
		return answerCacheResponse(req, r, ttl), nil
	})
	f.e = New(f.deps)
	f.e.afterAnswerJoin = func() { entered <- struct{}{} }
	t.Cleanup(func() { f.e.cancelTaskCaches()() })
	f.tick()
	if got := awaitSignal(t, f.waitCtx, sent); got.Refresh {
		t.Fatal("initial request is a Refresh")
	}
	awaitSignal(t, f.waitCtx, entered)
	f.clock.advance(20 * time.Minute)
	awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
	f.e.deps.Clock = cacheClock{f.clock, waits}
	f.tick()
	if task := f.task("t1"); task.Status != graph.Paused || task.PauseReason != graph.AnswerWait {
		t.Fatal("wait did not release its slot", task)
	}
	if f.e.readWorkersActive() {
		t.Fatal("human-wait cache worker blocks engine replacement")
	}
	if ttl != "" {
		if req := awaitSignal(t, f.waitCtx, sent); !req.Refresh {
			t.Fatal("elapsed human wait did not refresh the Task cache")
		}
	}
	return f, waits, sent
}

func answerCacheResponse(req codex.Request, r codex.Response, ttl string) codex.Response {
	r.Provider, r.Model, r.Account, r.CacheTTL = "claude", req.Model, "account-a", ttl
	r.Usage = codex.Usage{Input: 10000, CachedInput: 9000, Output: 3, Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}
	if req.Refresh {
		r.Usage.CachedInput = 10000
	}
	return r
}

func checkAnswerCacheJoin(t *testing.T) {
	f, waits, sent := newAnswerCacheFixture(t, "5m")
	worker := awaitSignal(t, f.waitCtx, waits)
	for range 5 {
		f.clock.advance(cacheRefreshInterval)
		if got := awaitSignal(t, f.waitCtx, sent); !got.Refresh {
			t.Fatal("human wait did not Refresh the implement request")
		}
		awaitSignal(t, f.waitCtx, waits)
	}
	call := newCacheCall(t)
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		if req.Refresh {
			r, err := call.complete(ctx)
			return answerCacheResponse(req, r, "5m"), err
		}
		select {
		case <-call.returned:
		default:
			t.Error("answer sent before the in-flight Refresh returned")
		}
		if worker.Err() == nil {
			t.Error("answer sent before Task worker cancellation")
		}
		checkRawAnswerRequest(t, req, "human_answer", "Use option A")
		return answerCacheResponse(req, writeSubmit("t1.txt", "option A\n"), "5m"), nil
	})
	f.clock.advance(cacheRefreshInterval)
	awaitSignal(t, f.waitCtx, sent)
	awaitSignal(t, f.waitCtx, call.entered)
	f.clock.advance(3 * time.Minute)
	if err := f.db.Tell(f.ctx, ref(f.task("t1")), "Use option A", "human"); err != nil {
		t.Fatal(err)
	}
	f.tick()
	awaitSignal(t, f.waitCtx, call.canceled)
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 2 || runs[1].Status != "running" {
		t.Fatal("worker joined before opening the new implement run", runs)
	}
	if len(sent) != 0 {
		t.Fatal("continuation crossed the held Refresh")
	}
	close(call.release)
	f.done()
	if got := awaitSignal(t, f.waitCtx, sent); got.Refresh {
		t.Fatal("old worker restarted instead of continuing implement")
	}
	checkAnswerCacheBasis(t, f, 1, 3000)
}

func checkAnswerCacheBasis(t *testing.T, f *fixture, round, gapSeconds int) {
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 2 || runs[1].Attempt != runs[0].Attempt || runs[1].Round != round {
		t.Fatal("answer did not continue the same attempt and round", runs)
	}
	events, err := f.db.Events(f.waitCtx, runs[1].ID)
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
			continue
		}
		if !record.Cache.Kept || record.Usage.CachedInput != 9000 || record.Cache.GapSeconds != gapSeconds {
			t.Fatal("answer lost the human-wait cache basis", event.Payload)
		}
		return
	}
	t.Fatal("continued main response missing")
}

func checkAnswerLineCache(t *testing.T) {
	f, _ := newLineFixture(t, oneTask())
	waits, sent := make(chan context.Context, 32), make(chan codex.Request, 32)
	f.e.deps.Clock = cacheClock{f.clock, waits}
	f.e.deps.Roles.Implementer.Provider = "claude"
	var worker context.Context
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		r := goalFixedSubmit("fixed\n", strings.Contains(requestText(req), "# Round 2"))
		if req.Refresh {
			r.Items, r.Status = nil, "incomplete"
		}
		if !req.Refresh && worker != nil && worker.Err() == nil {
			t.Error("line grant continuation did not join worker")
		}
		return answerCacheResponse(req, r, "5m"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passPacketReview(req), nil
	})
	t.Cleanup(func() { f.e.cancelTaskCaches()() })
	seedLineBlocked(t, f, "candidate")
	f.tick()
	f.waitJobs()
	awaitSignal(t, f.waitCtx, sent)
	worker = awaitSignal(t, f.waitCtx, waits)
	for range 6 {
		f.clock.advance(cacheRefreshInterval)
		if req := awaitSignal(t, f.waitCtx, sent); !req.Refresh {
			t.Fatal("line approval wait lost cache")
		}
		awaitSignal(t, f.waitCtx, waits)
	}
	f.clock.advance(3 * time.Minute)
	approveLines(t, f, "t1", "human")
	f.done()
	if req := awaitSignal(t, f.waitCtx, sent); req.Refresh {
		t.Fatal("line grant did not continue implement")
	}
	checkAnswerCacheBasis(t, f, 2, 1800)
}

func checkMergedCacheWait(t *testing.T) {
	t.Parallel()
	f, g := newMergedFix(t)
	waits, sent := make(chan context.Context, 32), make(chan codex.Request, 32)
	f.e.deps.Clock = cacheClock{f.clock, waits}
	entered, release := make(chan struct{}), make(chan struct{})
	g.before = func(n int) error {
		if n == 1 {
			close(entered)
			select {
			case <-release:
			case <-f.ctx.Done():
			}
		}
		return nil
	}
	var worker context.Context
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		r := writeSubmit("changed/file.go", "candidate\n")
		if req.Refresh {
			r.Items, r.Status = nil, "incomplete"
		} else if strings.Contains(requestText(req), "# Round 2") {
			if worker == nil || worker.Err() == nil {
				t.Error("merged fix did not join Task worker")
			}
			if err := checkMergedRequest(t, f, req, true); err != nil {
				return codex.Response{}, err
			}
			r = submitMergedFix()
		}
		return answerCacheResponse(req, r, "5m"), nil
	})
	t.Cleanup(func() { f.e.cancelTaskCaches()() })
	f.tick()
	awaitSignal(t, f.waitCtx, sent)
	awaitSignal(t, f.waitCtx, entered)
	f.tick()
	worker = awaitSignal(t, f.waitCtx, waits)
	f.clock.advance(cacheRefreshInterval)
	if req := awaitSignal(t, f.waitCtx, sent); !req.Refresh {
		t.Fatal("merge wait did not Refresh")
	}
	awaitSignal(t, f.waitCtx, waits)
	f.clock.advance(31 * time.Second)
	close(release)
	f.done()
	if req := awaitSignal(t, f.waitCtx, sent); req.Refresh {
		t.Fatal("merged tree fix did not enter implement")
	}
	assertMergedFixDone(t, f, g)
	checkCacheHistoryRecords(t, f, "round kept")
}

func checkAnswerCacheNoTTL(t *testing.T) {
	f, waits, sent := newAnswerCacheFixture(t, "")
	f.clock.advance(time.Hour)
	f.tick()
	if len(f.e.taskCaches) != 0 || len(waits) != 0 || len(sent) != 0 {
		t.Fatal("provider without TTL started a human-wait worker")
	}
}

func checkAnswerCacheEnd(t *testing.T, mode string) {
	f, waits, sent := newAnswerCacheFixture(t, "5m")
	worker := awaitSignal(t, f.waitCtx, waits)
	reads := 1
	if mode == "cost cap" {
		// Eleven reads include the elapsed-wait refresh observed by the fixture.
		reads = 10
	}
	for i := range reads {
		f.clock.advance(cacheRefreshInterval)
		if got := awaitSignal(t, f.waitCtx, sent); !got.Refresh {
			t.Fatal("human wait did not Refresh")
		}
		if i+1 < reads || mode != "cost cap" {
			awaitSignal(t, f.waitCtx, waits)
		}
	}
	endAnswerCache(t, f, mode, worker)
	awaitSignal(t, f.waitCtx, worker.Done())
	for range 3 {
		f.clock.advance(cacheRefreshInterval)
		f.e.Wake()
		f.tick()
	}
	if len(sent) != 0 {
		t.Fatal("finished human-wait worker restarted", mode)
	}
	if (mode == "closed" || mode == "paused") && len(f.e.taskCaches) != 0 {
		t.Fatal("finished worker not joined", mode)
	}
}

func endAnswerCache(t *testing.T, f *fixture, mode string, worker context.Context) {
	switch mode {
	case "cost cap":
		awaitSignal(t, f.waitCtx, worker.Done())
		requireText(t, f.log.String(), "cache refresh stopped: cost cap")
	case "closed":
		f.transition("t1", graph.Event{Kind: graph.Close, Reason: "no longer needed"})
		f.tick()
	case "paused":
		selectExecution(t, f, "task", "stop", "g1/t1")
		f.tick()
		state, err := f.db.TaskExecution(f.ctx, ref(f.task("t1")))
		if err != nil || state.Selected {
			t.Fatal("user stop did not deselect the waiting Task", state, err)
		}
	case "engine stop":
		if err := f.e.stop(f.ctx); err != nil {
			t.Fatal(err)
		}
	}
}
