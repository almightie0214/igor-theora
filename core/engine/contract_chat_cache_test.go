package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func caseDesignerChatCacheKeep(t *testing.T) {
	for _, minutes := range []int{10, 20} {
		t.Run(fmt.Sprint(minutes), fixtureBubble(func(t *testing.T) { checkChatCacheSchedule(t, minutes) }))
	}
	t.Run("cost cap before configured minutes", checkChatCacheCap)
	t.Run("late collection", checkChatCacheLate)
	t.Run("next turn", checkChatCacheNext)
	for _, tc := range []chatCacheTurnCase{
		{name: "expired", gap: 5 * time.Minute, fresh: true, memory: true},
		{name: "warm", gap: 5*time.Minute - time.Second},
		{name: "expires during memory selection", gap: 5*time.Minute - time.Second, selection: 2 * time.Second, memory: true, fresh: true},
		{name: "ttl unknown", gap: time.Hour, noTTL: true},
		{name: "slow main warm", mainDelay: 4 * time.Minute, gap: 2 * time.Minute},
		{name: "slow main expired", mainDelay: 4 * time.Minute, gap: 5 * time.Minute, fresh: true},
		{name: "tried main warm", mainDelay: 4 * time.Minute, tried: true, gap: 2 * time.Minute},
		{name: "tried main expired", mainDelay: 4 * time.Minute, tried: true, gap: 5 * time.Minute, fresh: true},
		{name: "refresh warm", refresh: "same", gap: 90 * time.Second},
		{name: "refresh expired", refresh: "same", gap: 5 * time.Minute, fresh: true},
		{name: "failed refresh warm", refresh: "failed", gap: 90 * time.Second},
		{name: "other account refresh", refresh: "other", gap: 90 * time.Second, fresh: true},
		{name: "slow refresh warm", refresh: "same", refreshDelay: 2 * time.Minute, gap: 5*time.Minute - time.Second},
		{name: "pending refresh boundary", refresh: "pending", gap: 31 * time.Second},
		{name: "pending refresh old", refresh: "pending", gap: 10 * time.Minute},
	} {
		t.Run(tc.name, fixtureBubble(func(t *testing.T) { checkChatCacheTurn(t, tc) }))
	}
	t.Run("review turn", fixtureBubble(checkChatCacheReview))
	t.Run("independent join", checkChatCacheIndependentJoin)
	t.Run("shutdown", checkChatCacheShutdown)
	for _, mode := range []string{"no ttl", "failed", "stopped", "steered", "compact", "stopping"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { checkChatCacheExcluded(t, mode) }))
	}
}

type chatCacheTurnCase struct {
	name, refresh                           string
	gap, mainDelay, refreshDelay, selection time.Duration
	fresh, noTTL, tried, memory             bool
}

func chatCacheTurnProvider(f *fixture, sent chan<- codex.Request, tc chatCacheTurnCase) script {
	return func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		sent <- req
		r := designAnswer(req, "answer")
		r.CacheTTL, r.Account = "5m", "account-a"
		r.Usage = codex.Usage{Input: 10000, CachedInput: 9000}
		if tc.noTTL {
			r.CacheTTL = ""
		}
		if n == 0 {
			f.clock.advance(tc.mainDelay)
			if tc.tried {
				r.Tried = []codex.Tried{{Provider: req.Provider, Model: req.Model, Account: "other", ErrorCode: "overloaded"}}
			}
		}
		if req.Refresh {
			if tc.refresh == "pending" {
				<-ctx.Done()
				return codex.Response{}, ctx.Err()
			}
			f.clock.advance(tc.refreshDelay)
			r.Items, r.Status = nil, "incomplete"
			switch tc.refresh {
			case "failed":
				r.Status = "failed"
			case "other":
				r.Account = "account-b"
			}
		}
		return r, nil
	}
}

func checkChatCacheTurn(t *testing.T, tc chatCacheTurnCase) {
	f, waits, sent := newChatCacheFixture(t)
	f.e.deps.ChatKeepMinutes = func() int { return 5 }
	f.provider.set("/designer", chatCacheTurnProvider(f, sent, tc))
	first := queueCacheChat(t, f, 0)
	f.tick()
	awaitSignal(t, f.waitCtx, sent)
	collectCacheChat(t, f, first, 0)
	first = readDesignTurn(t, f, first)
	if tc.refresh != "" {
		awaitSignal(t, f.waitCtx, waits)
		f.clock.advance(cacheRefreshInterval)
		if req := awaitSignal(t, f.waitCtx, sent); !req.Refresh {
			t.Fatal("expected Refresh", req)
		}
		// Join all runnable work: a completed refresh is persisted, or the provider is waiting for cancellation.
		synctest.Wait()
	} else {
		f.e.stopChatCache(first.ChatID)
	}
	f.clock.advance(tc.gap)
	// The five-minute keep window has ended for completed refreshes; pending calls are canceled by the next turn.
	if tc.refresh != "pending" {
		f.e.stopChatCache(first.ChatID)
	}
	selections := 0
	if tc.memory {
		f.write(".theora/assistant/memory/MEMORY.md", "- [Topic](topic.md) — topic\n")
		f.write(".theora/assistant/memory/topic.md", "topic")
		f.e.deps.Judge = &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
			selections++
			f.clock.advance(tc.selection)
			return map[string]float64{"topic.md": .9}, nil
		}}
	}
	next := queueCacheChat(t, f, first.ChatID)
	f.tick()
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, sent)
	checkChatCacheTurnRequest(t, f, first, next, req, tc.fresh)
	if tc.memory {
		want := 1
		if tc.selection > 0 {
			want = 2
		}
		if selections != want {
			t.Fatalf("memory selections=%d want=%d", selections, want)
		}
	}
	if tc.name == "expired" {
		f.e.stopChatCache(first.ChatID)
		third := queueCacheChat(t, f, first.ChatID)
		f.tick()
		finishDesigner(t, f)
		checkChatCacheTurnRequest(t, f, readDesignTurn(t, f, next), third, awaitSignal(t, f.waitCtx, sent), false)
	}
}

func checkChatCacheTurnRequest(t *testing.T, f *fixture, first, next store.DesignTurn, req codex.Request, fresh bool) {
	t.Helper()
	next = readDesignTurn(t, f, next)
	if next.Answer != "answer" || next.Error != "" {
		t.Fatal(next, f.log.String())
	}
	chain := designChainAt(t, f, next)
	if fresh {
		if len(req.Items) != 1 || !strings.HasPrefix(req.Items[0].Text, "# Chat\n") || chain.Prior != 0 || chain.Start != next.RunID {
			t.Fatal("expected fresh packet and chain", req.Items, chain)
		}
		requireText(t, f.log.String(), "design turn starts fresh", `"reason":"prior cache expired"`)
	} else {
		prior, _, err := conversationFromEvents(designRunEvents(t, f, first))
		designOK(t, err)
		checkDesignPrefix(t, req, prior.Items, "# Turn\n")
		if chain.Prior != first.RunID || chain.Start != designChainAt(t, f, first).Start {
			t.Fatal("expected inherited chain", chain)
		}
	}
}

func newChatCacheFixture(t *testing.T) (*fixture, chan context.Context, chan codex.Request) {
	f := newDesignFixture(t, nil)
	waits, sent := make(chan context.Context, 32), make(chan codex.Request, 32)
	f.e.deps.Clock = cacheClock{f.clock, waits}
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		r := designAnswer(req, "answer")
		r.CacheTTL, r.Account, r.Effort, r.ServiceTier = "5m", "account-a", req.Effort, req.ServiceTier
		r.Usage = codex.Usage{Input: 10000, CachedInput: 9000, Output: 3, Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}
		if req.Refresh {
			r.Status, r.Items = "incomplete", nil
		}
		return r, nil
	})
	t.Cleanup(func() { f.e.cancelChatCaches()() })
	return f, waits, sent
}

func queueCacheChat(t *testing.T, f *fixture, chat int64) store.DesignTurn {
	chat, id, err := f.db.AddDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: "continue", Model: `{"provider":"claude","model":"designer","effort":"high","context_tokens":166667}`}, f.clock.Now())
	designOK(t, err)
	return store.DesignTurn{ChatID: chat, ID: id}
}

func collectCacheChat(t *testing.T, f *fixture, turn store.DesignTurn, delay time.Duration) {
	job := f.e.designers[turn.ChatID]
	if job == nil {
		t.Fatal("chat job missing")
	}
	err := waitDesigner(t, f, job)
	job.done <- err
	designOK(t, err)
	f.clock.advance(delay)
	f.tick()
}

func checkChatCacheSchedule(t *testing.T, minutes int) {
	f, waits, sent := newChatCacheFixture(t)
	f.e.deps.ChatKeepMinutes = func() int { return minutes }
	turn := queueCacheChat(t, f, 0)
	f.tick()
	main := awaitSignal(t, f.waitCtx, sent)
	if main.CLI == nil || main.CLI.Tool == nil || main.CLI.Dir != f.e.deps.ProjectPath {
		t.Fatalf("main request lost designer CLI context: %+v", main.CLI)
	}
	collectCacheChat(t, f, turn, 0)
	worker := awaitSignal(t, f.waitCtx, waits)
	if f.e.readWorkersActive() {
		t.Fatal("cache-only worker blocks replacement")
	}
	reads := 0
	for elapsed := cacheRefreshInterval; elapsed < time.Duration(minutes)*time.Minute; elapsed += cacheRefreshInterval {
		f.clock.advance(cacheRefreshInterval)
		got := awaitSignal(t, f.waitCtx, sent)
		want := main
		want.Refresh, want.Fallback, want.CacheTTL = true, nil, "5m"
		want.Observer, want.ContextTokens, want.NeedsWindow = nil, 0, 0
		want.CLI = nil // Run-local paths and callbacks are not persisted in request events.
		if !reflect.DeepEqual(got, want) {
			t.Fatal("Refresh changed the last main request")
		}
		awaitSignal(t, f.waitCtx, waits)
		reads++
	}
	checkChatCacheRecords(t, f, turn, reads)
	f.clock.advance(time.Duration(minutes)*time.Minute - time.Duration(reads)*cacheRefreshInterval)
	awaitSignal(t, f.waitCtx, worker.Done())
	f.e.stopChatCache(turn.ChatID)
	f.clock.advance(time.Hour)
	if len(sent) != 0 {
		t.Fatal("Refresh after chat deadline")
	}
	checkChatCacheRecords(t, f, turn, reads)
}

func checkChatCacheCap(t *testing.T) {
	for _, tc := range []struct {
		model   string
		reads   int
		costCap bool
	}{
		{"claude-haiku-5-5", 11, true},
		{"claude-fable-5-2", 13, false},
	} {
		t.Run(tc.model, parallelFixtureBubble(func(t *testing.T) {
			bubblecheckChatCacheCap(t, tc.model, tc.reads, tc.costCap)
		}))
	}
}

func bubblecheckChatCacheCap(t *testing.T, model string, reads int, costCap bool) {
	f, waits, sent := newChatCacheFixture(t)
	f.e.deps.ChatKeepMinutes = func() int { return 60 }
	stopped := make(chan string, 2)
	f.e.deps.Logger = slog.New(cacheStopLog{f.e.deps.Logger.Handler(), stopped})
	respond := func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		r := designAnswer(req, "answer")
		r.Provider, r.Model, r.CacheTTL = "claude", model, "5m"
		r.Usage = codex.Usage{Input: 10000, CachedInput: 10000, Known: codex.UsageKnown{Input: true, CachedInput: true}}
		if req.Refresh {
			r.Status, r.Items = "incomplete", nil
		}
		return r, nil
	}
	f.provider.set("/designer", respond)
	f.provider.set("/"+model, respond)
	turn := queueCacheChat(t, f, 0)
	f.tick()
	awaitSignal(t, f.waitCtx, sent)
	collectCacheChat(t, f, turn, 0)
	worker := awaitSignal(t, f.waitCtx, waits)
	for n := 0; n < reads; n++ {
		f.clock.advance(cacheRefreshInterval)
		if req := awaitSignal(t, f.waitCtx, sent); !req.Refresh || req.Model != model {
			t.Fatal("not the target Refresh", req)
		}
		if n < reads-1 || !costCap {
			select {
			case <-waits:
			case got := <-stopped:
				t.Fatal("chat stopped early", got)
			}
		}
	}
	if costCap {
		if got := awaitSignal(t, f.waitCtx, stopped); !strings.Contains(got, "cost cap") {
			t.Fatal(got)
		}
	} else {
		f.clock.advance(time.Hour - time.Duration(reads)*cacheRefreshInterval - time.Second)
		if worker.Err() != nil {
			t.Fatal("chat ended before 60 minutes")
		}
		f.clock.advance(time.Second)
	}
	awaitSignal(t, f.waitCtx, worker.Done())
	f.e.stopChatCache(turn.ChatID)
	if got := strings.Contains(f.log.String(), "cache refresh stopped: cost cap"); got != costCap {
		t.Fatal("unexpected cost cap outcome", f.log.String())
	}
	f.clock.advance(time.Hour)
	if len(sent) != 0 {
		t.Fatal("chat Refresh after worker stopped")
	}
	turn = readDesignTurn(t, f, turn)
	events, err := f.db.Events(f.waitCtx, turn.RunID)
	designOK(t, err)
	requests, err := RunRequests(events)
	designOK(t, err)
	if len(requests) != reads+1 {
		t.Fatal("chat Refresh count", len(requests)-1, "want", reads)
	}
}

func checkChatCacheRecords(t *testing.T, f *fixture, turn store.DesignTurn, reads int) {
	turn = readDesignTurn(t, f, turn)
	events, err := f.db.Events(f.waitCtx, turn.RunID)
	designOK(t, err)
	requests, err := RunRequests(events)
	designOK(t, err)
	if len(requests) != reads+1 {
		t.Fatalf("requests=%d want=%d", len(requests), reads+1)
	}
	responses := 0
	var sent time.Time
	for _, event := range events {
		if event.Kind == agent.ModelRequest {
			sent = event.At
		}
		if event.Kind != agent.ModelResponse {
			continue
		}
		var record cacheObservation
		designOK(t, json.Unmarshal([]byte(event.Payload), &record))
		if record.Refresh {
			responses++
			if record.Usage.CachedInput != 9000 || !record.Sent.Equal(sent) {
				t.Fatal(event.Payload)
			}
		}
	}
	if responses != reads {
		t.Fatal("Refresh responses missing", responses, reads)
	}
	runs, err := f.db.Runs(f.waitCtx, designRef(), nil)
	designOK(t, err)
	for _, run := range runs {
		if run.ID == turn.RunID && runUsage(t, f, run.ID) != (store.Usage{Input: 10000 * (reads + 1), CachedInput: 9000 * (reads + 1), Output: 3 * (reads + 1)}) {
			t.Fatal("Refresh usage not added to finished run", runUsage(t, f, run.ID))
		}
	}
}

func checkChatCacheLate(t *testing.T) { synctest.Test(t, bubblecheckChatCacheLate) }

func bubblecheckChatCacheLate(t *testing.T) {
	f, waits, sent := newChatCacheFixture(t)
	turn := queueCacheChat(t, f, 0)
	f.tick()
	awaitSignal(t, f.waitCtx, sent)
	collectCacheChat(t, f, turn, 6*time.Minute)
	if got := awaitSignal(t, f.waitCtx, sent); !got.Refresh {
		t.Fatal("late collection did not Refresh immediately")
	}
	awaitSignal(t, f.waitCtx, waits)
	checkChatCacheRecords(t, f, turn, 1)
	// The deadline follows the stored run finish, not collection time.
	f.clock.advance(4 * time.Minute)
	f.e.stopChatCache(turn.ChatID)
	if len(sent) != 0 {
		t.Fatal("collection extended deadline")
	}
}

func checkChatCacheNext(t *testing.T) { synctest.Test(t, bubblecheckChatCacheNext) }

func bubblecheckChatCacheNext(t *testing.T) {
	f, waits, sent := newChatCacheFixture(t)
	first := queueCacheChat(t, f, 0)
	f.tick()
	awaitSignal(t, f.waitCtx, sent)
	collectCacheChat(t, f, first, 0)
	worker := awaitSignal(t, f.waitCtx, waits)
	other := queueCacheChat(t, f, 0)
	f.tick()
	awaitSignal(t, f.waitCtx, sent)
	collectCacheChat(t, f, other, 0)
	otherWorker := awaitSignal(t, f.waitCtx, waits)
	first = readDesignTurn(t, f, first)
	call := newCacheCall(t)
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		r := designAnswer(req, "answer")
		if req.Refresh {
			if req.RunID == fmt.Sprint(first.RunID) {
				var err error
				r, err = call.complete(ctx)
				if err != nil {
					return r, err
				}
			}
			r.Items, r.Status = nil, "incomplete"
		}
		r.Provider, r.Model, r.Account, r.CacheTTL = req.Provider, req.Model, "account-a", "5m"
		r.Usage = codex.Usage{Input: 10000, CachedInput: 9000, Output: 3, Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}
		return r, nil
	})
	f.clock.advance(cacheRefreshInterval)
	awaitSignal(t, f.waitCtx, sent)
	awaitSignal(t, f.waitCtx, sent)
	awaitSignal(t, f.waitCtx, call.entered)
	awaitSignal(t, f.waitCtx, waits)
	f.clock.advance(90 * time.Second)
	next := queueCacheChat(t, f, first.ChatID)
	// Context construction reads memory after joining the chat's Refresh worker.
	f.write(".theora/assistant/memory/MEMORY.md", "- [Topic](topic.md) — topic\n")
	f.write(".theora/assistant/memory/topic.md", "topic")
	f.e.deps.Judge = &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) {
		if worker.Err() == nil || otherWorker.Err() != nil {
			t.Error("context selected before join, or canceled another chat")
		}
		select {
		case <-call.returned:
		default:
			t.Error("context read before in-flight Refresh returned")
		}
		return map[string]float64{"topic.md": .9}, nil
	}}
	f.tick()
	awaitSignal(t, f.waitCtx, call.canceled)
	if len(sent) != 0 {
		t.Fatal("next request crossed an unjoined Refresh")
	}
	close(call.release)
	finishDesigner(t, f)
	req := awaitSignal(t, f.waitCtx, sent)
	if !strings.HasPrefix(req.Items[len(req.Items)-1].Text, "# Turn\n") {
		t.Fatal("next turn did not inherit conversation")
	}
	for _, event := range designRunEvents(t, f, next) {
		if event.Kind == agent.ModelResponse {
			var record cacheObservation
			designOK(t, json.Unmarshal([]byte(event.Payload), &record))
			if !record.Cache.Kept || record.Usage.CachedInput != 9000 || record.Cache.GapSeconds != 360 {
				t.Fatal("inherited Refresh basis lost", event.Payload)
			}
			return
		}
	}
	t.Fatal("next response missing")
}

func checkChatCacheReview(t *testing.T) {
	f, waits, sent := newChatCacheFixture(t)
	f.e.deps.ChatKeepMinutes = func() int { return 10 }
	first := queueCacheChat(t, f, 0)
	card := draftGoal("draft")
	card["design"] = reviewDraftText
	_, _, err := f.db.SaveDesignTurnDraft(f.ctx, first.ChatID, first.ID, "", []byte(briefJSON(card)), f.clock.Now())
	designOK(t, err)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		r := response(toolCall("reply", map[string]any{"text": "ready", "draft_action": &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1}}))
		r.Provider, r.Model, r.Account, r.CacheTTL = req.Provider, req.Model, "account-a", "5m"
		r.Usage = codex.Usage{Input: 10000, CachedInput: 9000}
		if req.Refresh {
			r.Items, r.Status = nil, "incomplete"
		}
		return r, nil
	})
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	f.provider.set("/reviewer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		close(entered)
		select {
		case <-release:
			r := passReview()
			r.Provider, r.Model = req.Provider, req.Model
			return r, nil
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
	})
	f.tick()
	awaitSignal(t, f.waitCtx, sent)
	collectCacheChat(t, f, first, 0)
	worker := awaitSignal(t, f.waitCtx, waits)
	awaitSignal(t, f.waitCtx, entered)
	first = readDesignTurn(t, f, first)
	for n := 0; n < 2; n++ {
		f.clock.advance(cacheRefreshInterval)
		got := awaitSignal(t, f.waitCtx, sent)
		if !got.Refresh || got.RunID != fmt.Sprint(first.RunID) {
			t.Fatal("review did not keep designer's cache", got)
		}
		awaitSignal(t, f.waitCtx, waits)
		if n == 0 {
			release <- struct{}{}
			job := f.e.designers[first.ChatID]
			review := store.DesignTurn{ChatID: first.ChatID, ID: job.turnID}
			collectCacheChat(t, f, review, 0)
			if worker.Err() != nil {
				t.Fatal("collecting review stopped designer cache")
			}
		}
	}
	// Review collection at 4m30s must not extend the original 10-minute budget.
	f.clock.advance(time.Minute)
	awaitSignal(t, f.waitCtx, worker.Done())
	f.e.stopChatCache(first.ChatID)
	f.clock.advance(time.Hour)
	if len(sent) != 0 {
		t.Fatal("review extended designer cache deadline")
	}
	events, err := f.db.Events(f.waitCtx, first.RunID)
	designOK(t, err)
	requests, err := RunRequests(events)
	designOK(t, err)
	if len(requests) != 3 {
		t.Fatal("designer Refresh records missing", len(requests))
	}
}

func checkChatCacheExcluded(t *testing.T, mode string) {
	f, waits, sent := newChatCacheFixture(t)
	turn := queueCacheChat(t, f, 0)
	if mode == "no ttl" {
		f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			sent <- req
			return designAnswer(req, "answer"), nil
		})
	}
	f.tick()
	awaitSignal(t, f.waitCtx, sent)
	job := f.e.designers[turn.ChatID]
	err := waitDesigner(t, f, job)
	job.done <- err
	designOK(t, err)
	turn = readDesignTurn(t, f, turn)
	if mode != "no ttl" && mode != "stopping" {
		applyChatCacheOutcome(t, f, turn, mode)
	}
	if mode == "stopping" {
		designOK(t, f.e.stop(f.ctx))
	} else {
		f.tick()
	}
	f.clock.advance(time.Hour)
	if len(f.e.chatCaches) != 0 || len(waits) != 0 || len(sent) != 0 {
		t.Fatal("ineligible chat started a cache worker", mode)
	}
}

func applyChatCacheOutcome(t *testing.T, f *fixture, turn store.DesignTurn, mode string) {
	switch mode {
	case "failed", "stopped", "steered":
		applyDesignBoundary(t, f, turn, mode)
	case "compact":
		executionSQL(t, f, fmt.Sprintf("UPDATE design_turns SET kind='compact' WHERE id=%d", turn.ID))
	}
}

func checkChatCacheShutdown(t *testing.T) { synctest.Test(t, bubblecheckChatCacheShutdown) }

func bubblecheckChatCacheShutdown(t *testing.T) {
	f, waits, sent := newChatCacheFixture(t)
	call := newCacheCall(t)
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		if req.Refresh {
			return call.complete(ctx)
		}
		r := designAnswer(req, "answer")
		r.CacheTTL = "5m"
		return r, nil
	})
	turn := queueCacheChat(t, f, 0)
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- f.e.Run(ctx) }()
	awaitSignal(t, f.waitCtx, sent)
	awaitSignal(t, f.waitCtx, waits)
	f.clock.advance(cacheRefreshInterval)
	awaitSignal(t, f.waitCtx, call.entered)
	cancel()
	awaitSignal(t, f.waitCtx, call.canceled)
	select {
	case err := <-done:
		t.Fatal("Run returned while cache worker still held", err)
	default:
	}
	close(call.release)
	awaitSignal(t, f.waitCtx, done)
	awaitSignal(t, f.waitCtx, call.returned)
	turn = readDesignTurn(t, f, turn)
	events, err := f.db.Events(f.waitCtx, turn.RunID)
	designOK(t, err)
	if events[len(events)-1].Kind != agent.ModelResponse || !strings.Contains(events[len(events)-1].Payload, `"Refresh":true`) || runUsage(t, f, turn.RunID) != (store.Usage{Input: 16, CachedInput: 9, Output: 4}) {
		t.Fatal("Run returned before Refresh result persisted", events)
	}
}

func checkChatCacheIndependentJoin(t *testing.T) {
	synctest.Test(t, bubblecheckChatCacheIndependentJoin)
}

func bubblecheckChatCacheIndependentJoin(t *testing.T) {
	f, waits, sent := newChatCacheFixture(t)
	call := newCacheCall(t)
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		if req.Refresh {
			return call.complete(ctx)
		}
		r := designAnswer(req, "answer")
		r.CacheTTL = "5m"
		return r, nil
	})
	first := queueCacheChat(t, f, 0)
	f.tick()
	awaitSignal(t, f.waitCtx, sent)
	collectCacheChat(t, f, first, 0)
	awaitSignal(t, f.waitCtx, waits)
	f.clock.advance(cacheRefreshInterval)
	awaitSignal(t, f.waitCtx, sent)
	awaitSignal(t, f.waitCtx, call.entered)
	next := queueCacheChat(t, f, first.ChatID)
	f.tick()
	awaitSignal(t, f.waitCtx, call.canceled)
	other := queueCacheChat(t, f, 0)
	f.tick()
	if req := awaitSignal(t, f.waitCtx, sent); req.Refresh || req.RunID != fmt.Sprint(readDesignTurn(t, f, other).RunID) {
		t.Fatal("another chat did not start its own main request")
	}
	collectCacheChat(t, f, other, 0)
	awaitSignal(t, f.waitCtx, waits)
	if row := readDesignTurn(t, f, other); row.Answer != "answer" || f.e.designers[other.ChatID] != nil {
		t.Fatal("another chat's completed job was not collected", row)
	}
	close(call.release)
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, next); row.Answer != "answer" {
		t.Fatal("joining chat did not finish after release", row)
	}
}
