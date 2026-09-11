package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestConfirmationKeepsSuccessorUntilItsOwnAck(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) }))
	defer server.Close()
	e := NewCodexExecutor(s, DispatchPort{Validate: func(context.Context, ReservationResult, CallExecutionClaim) error { return nil }, ApplyAction: func(context.Context, SettlementAction) (SettlementAck, error) {
		return SettlementAck{}, errors.New("lost ack")
	}})
	e.transport.endpoint = server.URL
	original, err := e.Dispatch(ctx, c)
	if err == nil {
		t.Fatal("missing injected failure")
	}
	old, found, err := s.pendingSettlement(ctx, c.Run, original.Dispatch)
	if err != nil || !found || old.Outcome != "effect_unknown" {
		t.Fatal(old, err)
	}
	confirmation := CallConfirmation{Lane: c.Lane, Run: c.Run, Dispatch: original.Dispatch, RecordID: "termination", RequestDigest: original.RequestDigest, EvidenceReference: "verified-receipt", Source: "provider_receipt", ObservedAt: time.Now(), ReceiptDigest: sha256.Sum256([]byte("verified")), Effect: "ended"}
	if err := s.recordCallConfirmation(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	still, _, err := s.pendingSettlement(ctx, c.Run, original.Dispatch)
	if err != nil || !reflect.DeepEqual(old, still) {
		t.Fatal("issued command changed", err)
	}
	assertDelayedSettlementAck(t, s, c.Run, old)
	assertConfirmationUsage(t, s, c, original, confirmation)
}

func assertDelayedSettlementAck(t *testing.T, s *Store, run AgentRunID, old SettlementAction) {
	t.Helper()
	ctx := context.Background()
	ack := SettlementAck{old.Reservation.ReservationID, old.Outcome, old.EvidenceRef, old.Reconcile}
	if err := s.acknowledgeSettlement(ctx, run, old, ack); err != nil {
		t.Fatal(err)
	}
	next, found, err := s.pendingSettlement(ctx, run, old.Reservation.Binding.Dispatch)
	if err != nil || !found || next.ID == old.ID || next.Outcome != "terminated" {
		t.Fatal(next, err)
	}
	if err := s.acknowledgeSettlement(ctx, run, old, ack); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	after, found, err := reopened.pendingSettlement(ctx, run, old.Reservation.Binding.Dispatch)
	if err != nil || !found || !reflect.DeepEqual(after, next) {
		t.Fatal("late ack erased release", err)
	}
	wrong := ack
	if err := reopened.acknowledgeSettlement(ctx, run, next, wrong); !errors.Is(err, ErrConflict) {
		t.Fatal("wrong action ack accepted", err)
	}
}

func assertConfirmationUsage(t *testing.T, s *Store, c CodexDispatchCommand, original DispatchEvidence, confirmation CallConfirmation) {
	t.Helper()
	ctx := context.Background()
	if err := s.recordCallConfirmation(ctx, confirmation); err != nil {
		t.Fatal("record replay", err)
	}
	confirmation.EvidenceReference = "contradiction"
	if err := s.recordCallConfirmation(ctx, confirmation); !errors.Is(err, ErrConflict) {
		t.Fatal("record overwritten", err)
	}
	confirmation.RecordID = "usage"
	confirmation.Effect = ""
	value := uint64(5)
	confirmation.Usage.Input = InvocationMeasure{Value: &value, Unit: "tokens", Inclusion: "total", Source: "provider_receipt"}
	if err := s.recordCallConfirmation(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	if err := s.recordCallConfirmation(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	confirmation.RecordID = "usage-again"
	if err := s.recordCallConfirmation(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	if err := s.transaction(ctx, func(tx *sql.Tx) error {
		b, err := loadRunBudget(ctx, tx, c.Run)
		if err != nil {
			return err
		}
		if len(b.SettlementActions) != 2 || b.InvocationMeterTotal("input").Known != 5 || b.InvocationMeterTotal("output").Value != nil {
			t.Fatal("duplicate action or usage", b)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	saved, err := s.DispatchEvidence(ctx, c.Lane, c.Run, original.Dispatch)
	if err != nil || !reflect.DeepEqual(saved, original) {
		t.Fatal("original response changed", err)
	}
	value = 6
	confirmation.RecordID = "conflicting-usage"
	if err := s.recordCallConfirmation(ctx, confirmation); !errors.Is(err, ErrConflict) {
		t.Fatal("known usage overwritten", err)
	}
}
