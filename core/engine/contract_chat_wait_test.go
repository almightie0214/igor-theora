package engine

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
)

func standbyFailedInput(t *testing.T, f *fixture, kind string) store.DesignTurn {
	if kind == "input" {
		return queueDesign(t, f, 0, "retained input")
	}
	turn, err := f.db.AcceptDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "question", AcceptsChoices: true, Model: `{"provider":"codex","model":"designer","context_tokens":166667}`}, f.clock.Now())
	designOK(t, err)
	card := []byte(`{"questions":[{"title":"question","options":[{"id":"a","label":"chosen"},{"id":"b","label":"other"}],"recommended":"a"}]}`)
	designOK(t, f.db.AnswerDesignTurn(f.ctx, turn.ID, 0, "question", store.DesignTurnMeta{Decision: card}, f.clock.Now()))
	answer, err := f.db.AnswerDesignChoice(f.ctx, turn.ChatID, turn.ID, []store.DesignAnswer{{OptionID: "a"}}, store.DesignTurnInput{RequestID: "standby-answer"}, f.clock.Now())
	designOK(t, err)
	return answer.DesignTurn
}

func checkChatFailureWait(t *testing.T, cause, kind string) {
	f := newDesignFixture(t, nil)
	stamp := f.clock.Now()
	setAuthFileTime(t, "codex", stamp)
	turn := standbyFailedInput(t, f, kind)
	requests, answer := make(chan codex.Request, 8), make(chan struct{})
	attemptCalls := 1
	scans := make(chan int, 64)
	f.e.afterChat = func() {
		select {
		case scans <- len(f.e.chat.designers):
		default:
		}
	}
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		if n < attemptCalls {
			switch cause {
			case "credit":
				return codex.Response{Status: "failed", ErrorCode: "credit_balance_exhausted", Error: "no credits"}, nil
			case "usage_not_included":
				return codex.Response{Status: "failed", ErrorCode: "usage_not_included", Error: "subscription"}, nil
			case "rejected":
				return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "login"}
			case "exhausted":
				return codex.Response{}, &codex.ErrAccountExhausted{}
			default:
				return codex.Response{}, codex.ErrProviderUnavailable
			}
		}
		select {
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		case <-answer:
			return designAnswer(req, "standby answer"), nil
		}
	})
	done := make(chan error, 1)
	go func() { done <- f.e.Run(f.ctx) }()
	want := attemptCalls
	defer func() { f.cancel(); checkStandbyJoined(t, f, <-done, nil, want) }()
	first := awaitSignal(t, f.waitCtx, requests)
	awaitStandbyIdle(t, f, scans, requests, want)
	failed := readDesignTurn(t, f, turn)
	state, err := f.db.DesignInputState(f.ctx, turn.ChatID)
	designOK(t, err)
	if failed.RunID == 0 || failed.Answer != "" || failed.Error != "" || !state.QueuePaused {
		t.Fatal("provider failure did not retain the unfinished input", failed, state)
	}
	assertDesignProviderWait(t, f, failed, cause == "rejected" || cause == "usage_not_included")
	checkStandbyOtherChat(t, f)
	for range 20 {
		f.e.Wake()
	}
	awaitStandbyIdle(t, f, scans, requests, want)
	if cause == "rejected" || cause == "usage_not_included" {
		f.clock.advance(time.Hour)
		setAuthFileTime(t, "claude", stamp.Add(time.Hour))
		f.e.Wake()
		awaitStandbyIdle(t, f, scans, requests, want)
		setAuthFileTime(t, "codex", stamp.Add(time.Hour))
		f.e.Wake()
	} else {
		f.clock.advance(f.e.settings().Limits.ProviderBackoffInitial - time.Second)
		f.e.Wake()
		awaitStandbyIdle(t, f, scans, requests, want)
		f.clock.advance(time.Second)
	}
	want++
	next := awaitSignal(t, f.waitCtx, requests)
	if next.CacheKey != first.CacheKey {
		t.Fatal("retry changed the originating chat", next.CacheKey, first.CacheKey)
	}
	close(answer)
	waitStandbyTurn(t, f, turn, false)
	if row := readDesignTurn(t, f, turn); row.RunID == failed.RunID || row.Kind != turn.Kind {
		t.Fatal("retry did not continue the same input in a new run", row, failed)
	}
}

func checkChatTerminalFailure(t *testing.T, cause, kind string) {
	f := newDesignFixture(t, nil)
	turn := standbyFailedInput(t, f, kind)
	requests, scans := make(chan codex.Request, 8), make(chan int, 64)
	f.e.afterChat = func() {
		select {
		case scans <- len(f.e.chat.designers):
		default:
		}
	}
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		switch cause {
		case "incomplete":
			return codex.Response{Status: "incomplete"}, nil
		case "request":
			return codex.Response{}, &codex.ErrRequestRejected{Status: 400, Body: "invalid arguments"}
		default:
			return codex.Response{Status: "failed", Error: "refusal"}, nil
		}
	})
	done := make(chan error, 1)
	go func() { done <- f.e.Run(f.ctx) }()
	calls := 1
	defer func() { f.cancel(); checkStandbyJoined(t, f, <-done, nil, calls) }()
	first := awaitSignal(t, f.waitCtx, requests)
	if cause == "incomplete" {
		calls = 2
		if second := awaitSignal(t, f.waitCtx, requests); second.RunID != first.RunID {
			t.Fatal("incomplete retry left its owning run", first.RunID, second.RunID)
		}
	}
	awaitStandbyIdle(t, f, scans, requests, calls)
	assertDesignInternalFailure(t, f, readDesignTurn(t, f, turn))
	for range 20 {
		f.e.Wake()
	}
	awaitStandbyIdle(t, f, scans, requests, calls)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requests <- req
		return designAnswer(req, "standby answer"), nil
	})
	next := queueDesign(t, f, turn.ChatID, "following request")
	calls++
	f.e.Wake()
	awaitSignal(t, f.waitCtx, requests)
	waitStandbyTurn(t, f, next, false)
}

func awaitStandbyIdle(t *testing.T, f *fixture, scans <-chan int, requests <-chan codex.Request, want int) {
	for {
		select {
		case <-requests:
			t.Fatal("failed chat retried before its own wait condition changed")
		case jobs := <-scans:
			if jobs == 0 {
				if f.provider.count("/designer") != want {
					t.Fatal("duplicate completion/wake retried a failed input")
				}
				return
			}
		case <-f.waitCtx.Done():
			t.Fatal("failed chat was not collected", f.log.String())
		}
	}
}

func checkStandbyOtherChat(t *testing.T, f *fixture) {
	seen := make(chan codex.Request, 1)
	f.provider.set("/healthy", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		return designAnswer(req, "standby answer"), nil
	})
	other, err := f.db.AcceptDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "independent", Model: `{"provider":"codex","model":"healthy","context_tokens":166667}`}, f.clock.Now())
	designOK(t, err)
	f.e.Wake()
	awaitSignal(t, f.waitCtx, seen)
	waitStandbyTurn(t, f, other.DesignTurn, false)
}
