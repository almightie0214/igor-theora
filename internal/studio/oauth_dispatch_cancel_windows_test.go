package studio

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOAuthCancellationAfterIntentReopensNoDispatch(t *testing.T) {
	path, s, c := oauthDispatchFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wire, err := EncodeCodexInvocation(c.Request, c.Mappings, c.Private)
	if err != nil {
		t.Fatal(err)
	}
	selection, intent, err := s.beginOAuthDispatch(ctx, c, wire)
	if err != nil {
		t.Fatal(err)
	}
	cancel() // The durable intent exists, but transport has not been entered.
	interrupted := errors.New("settlement interrupted")
	settlements := 0
	e := newTestCodexExecutor(s, fixtureDispatchPort{
		Validate: func(context.Context, ReservationResult) error {
			t.Fatal("authorization reached after cancellation")
			return nil
		},
		Settle: func(ctx context.Context, r ReservationResult, out DispatchEvidence) error {
			settlements++
			if ctx.Err() != nil || !out.OAuth.NoDispatch || r != intent.Reservation {
				t.Error("invalid detached no-dispatch settlement")
			}
			return interrupted
		},
	})
	out, err := e.dispatchIntent(ctx, c, wire, selection, intent, time.Now())
	if !errors.Is(err, interrupted) || settlements != 1 || !out.OAuth.NoDispatch {
		t.Fatalf("no-dispatch settlement: %v, calls=%d", err, settlements)
	}
	s.Shutdown()
	if err = s.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	e.store = s
	ctx = context.Background()
	saved, err := s.DispatchEvidence(ctx, c.Lane, c.Run, intent.Dispatch)
	if err != nil || saved.OAuth == nil || !saved.OAuth.NoDispatch {
		t.Fatalf("durable no-dispatch missing: %v", err)
	}
	assertOAuthBudgetReceipt(t, s, c, false, true)
	setTestSettlement(e, func(context.Context, ReservationResult, DispatchEvidence) error { return nil })
	if err = e.SettleDispatch(ctx, c.Lane, c.Run, intent.Dispatch); err != nil {
		t.Fatal(err)
	}
	assertOAuthBudgetReceipt(t, s, c, false, false)
	if _, err = e.Dispatch(ctx, c); err == nil {
		t.Fatal("duplicate intent accepted")
	}
}
