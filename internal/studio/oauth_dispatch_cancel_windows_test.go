package studio

import (
	"context"
	"errors"
	"net/http"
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
	e := newTestCodexExecutor(s, fixtureCallObserver{
		Validate: func(context.Context, CallOperation) error {
			t.Fatal("authorization reached after cancellation")
			return nil
		},
		Settle: func(ctx context.Context, r CallOperation, out DispatchEvidence) error {
			settlements++
			if ctx.Err() != nil || !out.Invocation.NoDispatch || r != intent.Operation {
				t.Error("invalid detached no-dispatch settlement")
			}
			return interrupted
		},
	})
	out, err := e.dispatchIntent(ctx, c, wire, selection, intent, time.Now())
	if !errors.Is(err, interrupted) || settlements != 1 || !out.Invocation.NoDispatch {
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
	if err != nil || saved.OAuth == nil || !saved.Invocation.NoDispatch {
		t.Fatalf("durable no-dispatch missing: %v", err)
	}
	assertOAuthBudgetReceipt(t, s, c, false, true)
	setTestSettlement(e, func(context.Context, CallOperation, DispatchEvidence) error { return nil })
	if err = e.SettleDispatch(ctx, c.Lane, c.Run, intent.Dispatch); err != nil {
		t.Fatal(err)
	}
	assertOAuthBudgetReceipt(t, s, c, false, false)
	if _, err = e.Dispatch(ctx, c); err == nil {
		t.Fatal("duplicate intent accepted")
	}
}

func TestOAuthCancellationDuringTransportKeepsUnknownEffect(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	entered := make(chan struct{})
	e := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }, Settle: func(_ context.Context, _ CallOperation, out DispatchEvidence) error {
		if out.Invocation.NoDispatch || out.Invocation.Result.Terminal.Effect != "" {
			t.Error("transport cancellation fabricated terminal evidence")
		}
		return nil
	}})
	e.transport.client = &http.Client{Transport: cancellationRoundTrip{entered}}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan DispatchEvidence, 1)
	go func() {
		out, _ := e.Dispatch(ctx, c)
		done <- out
	}()
	<-entered
	cancel()
	out := <-done
	var retries int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='retry_disposition'`, out.Dispatch).Scan(&retries); err != nil {
		t.Fatal(err)
	}
	if retries != 0 {
		t.Fatal("operator cancellation authorized a model retry")
	}
}

type cancellationRoundTrip struct{ entered chan struct{} }

func (transport cancellationRoundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	close(transport.entered)
	<-request.Context().Done()
	return nil, request.Context().Err()
}
