package flow

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestContinuationAllowsOnlyItsOwnNewActiveReservation(t *testing.T) {
	r, previous := callSettlementFixture(t)
	ctx := context.Background()
	if _, err := r.SettleCall(ctx, SettleCallCommand{CommandID: "done", Reservation: previous, Outcome: CallTerminated, EvidenceRef: "canonical-end"}); err != nil {
		t.Fatal(err)
	}
	current := previous.Binding
	current.CommandID, current.Invocation, current.Dispatch = "next", "next-inv", "next-http"
	command := CallContinuationCommand{Current: current, Previous: previous, UsageSettled: true, QuotaAvailable: true}
	if err := r.AuthorizeCallContinuation(ctx, command); err != nil {
		t.Fatal("before reserve", err)
	}
	reservation, err := r.ReserveCall(ctx, current, (current).ExecutionClaim())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.AuthorizeCallContinuation(ctx, command); err != nil {
		t.Fatal("own hold blocked continuation", err)
	}
	command.Current.Dispatch = "foreign"
	if err := r.AuthorizeCallContinuation(ctx, command); !errors.Is(err, ErrCallSettlement) {
		t.Fatal("foreign hold ignored", err)
	}
	command.Current = current
	command.UsageSettled = false
	if err := r.AuthorizeCallContinuation(ctx, command); !errors.Is(err, ErrCallSettlement) {
		t.Fatal("unknown meter admitted", err)
	}
	command.UsageSettled = true
	if _, err := r.SettleCall(ctx, SettleCallCommand{CommandID: "unknown", Reservation: reservation, Outcome: CallEffectUnknown, EvidenceRef: "lost"}); err != nil {
		t.Fatal(err)
	}
	if err := r.AuthorizeCallContinuation(ctx, command); !errors.Is(err, ErrCallSettlement) {
		t.Fatal("quarantined self hold ignored", err)
	}
}

func TestContinuationReusesOwnReservationAfterTakeover(t *testing.T) {
	r, previous := callSettlementFixture(t)
	ctx := context.Background()
	if _, err := r.SettleCall(ctx, SettleCallCommand{CommandID: "done", Reservation: previous, Outcome: CallTerminated, EvidenceRef: "ended"}); err != nil {
		t.Fatal(err)
	}
	current := previous.Binding
	current.CommandID, current.Invocation, current.Dispatch = "next", "next-inv", "next-http"
	if _, err := r.ReserveCall(ctx, current, current.ExecutionClaim()); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, r.store.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.Initialize(ctx, RuntimePolicy{Capacity: 2, LeaseDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	claim, err := reopened.Claim(ctx, ClaimCommand{Project: current.Project, Goal: validBundle().ID, CommandID: "takeover"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	command := CallContinuationCommand{Current: current, Previous: previous, UsageSettled: true, QuotaAvailable: true}
	if err := reopened.AuthorizeCallContinuation(ctx, command); err == nil {
		t.Fatal("old owner accepted")
	}
	command.Current.Epoch, command.Current.ClaimToken = claim.Request.Epoch, claim.Request.ClaimToken
	if err := reopened.AuthorizeCallContinuation(ctx, command); err != nil {
		t.Fatal("same reserved call blocked new owner", err)
	}
	command.Current.Dispatch = "different-call"
	if err := reopened.AuthorizeCallContinuation(ctx, command); !errors.Is(err, ErrCallSettlement) {
		t.Fatal("foreign hold accepted", err)
	}
}
