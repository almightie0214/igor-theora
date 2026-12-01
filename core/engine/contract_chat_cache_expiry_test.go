package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseDesignerChatCacheExpiry(t *testing.T) {
	for _, tc := range []chatCacheTurnCase{
		{name: "expired", gap: 5 * time.Minute, fresh: true, memory: true},
		{name: "warm", gap: 5*time.Minute - time.Second},
		{name: "recorded refresh warm", gap: 90 * time.Second, recordedRefresh: true},
		{name: "recorded refresh expired", gap: 5 * time.Minute, recordedRefresh: true, fresh: true},
		{name: "expires during memory selection", gap: 5*time.Minute - time.Second, selection: 2 * time.Second, memory: true, fresh: true},
		{name: "ttl unknown", gap: time.Hour, noTTL: true},
		{name: "slow main warm", mainDelay: 4 * time.Minute, gap: 2 * time.Minute},
		{name: "slow main expired", mainDelay: 4 * time.Minute, gap: 5 * time.Minute, fresh: true},
		{name: "tried main warm", mainDelay: 4 * time.Minute, tried: true, gap: 2 * time.Minute},
		{name: "tried main expired", mainDelay: 4 * time.Minute, tried: true, gap: 5 * time.Minute, fresh: true},
	} {
		t.Run(tc.name, fixtureBubble(func(t *testing.T) { checkChatCacheTurn(t, tc) }))
	}
}

type chatCacheTurnCase struct {
	name                        string
	recordedRefresh             bool
	gap, mainDelay, selection   time.Duration
	fresh, noTTL, tried, memory bool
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
		return r, nil
	}
}

func checkChatCacheTurn(t *testing.T, tc chatCacheTurnCase) {
	f, sent := newChatCacheFixture(t)
	f.provider.set("/designer", chatCacheTurnProvider(f, sent, tc))
	first := queueCacheChat(t, f, 0)
	f.tick()
	firstRequest := awaitSignal(t, f.waitCtx, sent)
	collectCacheChat(t, f, first, 0)
	first = readDesignTurn(t, f, first)
	if tc.recordedRefresh {
		f.clock.advance(4*time.Minute + 30*time.Second)
		firstRequest.Refresh = true
		appendRestartEvent(t, f, first.RunID, agent.ModelRequest, firstRequest, f.clock.Now())
		appendRestartEvent(t, f, first.RunID, agent.ModelResponse, codex.Response{Refresh: true, Status: "incomplete", Provider: "claude", Model: "designer", Account: "account-a"}, f.clock.Now())
	}
	f.clock.advance(tc.gap)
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

func newChatCacheFixture(t *testing.T) (*fixture, chan codex.Request) {
	f := newDesignFixture(t, nil)
	sent := make(chan codex.Request, 32)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		sent <- req
		r := designAnswer(req, "answer")
		r.CacheTTL, r.Account, r.Effort, r.ServiceTier = "5m", "account-a", req.Effort, req.ServiceTier
		r.Usage = codex.Usage{Input: 10000, CachedInput: 9000, Output: 3, Known: codex.UsageKnown{Input: true, CachedInput: true, Output: true}}
		return r, nil
	})
	return f, sent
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
