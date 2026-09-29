package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func confirmedUnsentCall(t *testing.T) (*Store, CodexDispatchCommand, DispatchEvidence, CallConfirmation) {
	t.Helper()
	_, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	wire, err := EncodeCodexInvocation(c.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, out, err := s.beginOAuthDispatch(ctx, c, wire)
	if err != nil {
		t.Fatal(err)
	}
	confirmation := CallConfirmation{Lane: c.Lane, Run: c.Run, Dispatch: out.Dispatch, RecordID: "not-dispatched", RequestDigest: out.RequestDigest, EvidenceReference: "verified-absence", Source: "provider_receipt", ObservedAt: time.Now(), ReceiptDigest: sha256.Sum256([]byte("verified-absence")), Effect: "not_dispatched"}
	if err := s.recordCallConfirmation(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	return s, c, out, confirmation
}

func TestLateResponseContradictsNoDispatch(t *testing.T) {
	s, _, out, _ := confirmedUnsentCall(t)
	ctx := context.Background()
	out.Status = 200
	out.Invocation.Result.Terminal.Effect = "ended"
	if err := s.saveDispatch(ctx, out); !errors.Is(err, ErrConflict) {
		t.Fatal("late contradictory original response accepted", err)
	}
}

func TestLateAmbiguousResponseAndUsageKeepNoDispatch(t *testing.T) {
	s, c, out, confirmation := confirmedUnsentCall(t)
	ctx := context.Background()
	if err := s.saveDispatch(ctx, out); err != nil {
		t.Fatal(err)
	}
	confirmation.RecordID = "usage-only"
	confirmation.Effect = ""
	zero := uint64(0)
	confirmation.Usage.Input = InvocationMeasure{Value: &zero, Unit: "tokens", Inclusion: "total", Source: "provider-receipt"}
	if err := s.recordCallConfirmation(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	var b BudgetSummary
	if err := s.db.QueryRow("SELECT summary FROM studio_budget_accounts WHERE head=?", c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	if b.Steps != 0 || len(b.InvocationMeters) != 0 || len(b.SettlementActions) != 1 {
		t.Fatal("unsent call charged or action duplicated")
	}
	confirmation.RecordID = "nonzero-usage"
	zero = 1
	if err := s.recordCallConfirmation(ctx, confirmation); !errors.Is(err, ErrConflict) {
		t.Fatal("nonzero unsent usage accepted", err)
	}
}
