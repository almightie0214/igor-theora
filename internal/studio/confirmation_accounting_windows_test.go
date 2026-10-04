package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func settledConfirmationFixture(t *testing.T) (*Store, CodexDispatchCommand, DispatchEvidence, LoopResult) {
	t.Helper()
	_, s, c := oauthDispatchFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, nativeFinalStream()) }))
	t.Cleanup(server.Close)
	e := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }})
	e.transport.endpoint = server.URL
	out, err := e.Dispatch(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	loop, _ := json.Marshal(LoopCommand{Lane: c.Lane, Run: c.Run})
	if _, err := s.db.Exec(`INSERT INTO studio_loops(run_id,request) VALUES(?,?)`, c.Run, loop); err != nil {
		t.Fatal(err)
	}
	var budget BudgetSummary
	if err := s.transaction(context.Background(), func(tx *sql.Tx) error {
		var err error
		budget, err = loadRunBudget(context.Background(), tx, c.Run)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return s, c, out, LoopResult{Run: c.Run, Outcome: "completed", Budget: &budget}
}

func optionalUsageConfirmation(c CodexDispatchCommand, out DispatchEvidence) CallConfirmation {
	zero := uint64(0)
	return CallConfirmation{Lane: c.Lane, Run: c.Run, Dispatch: out.Dispatch, RecordID: "optional-cache", RequestDigest: out.RequestDigest, Source: "provider_receipt", EvidenceReference: "verified-cache-usage", ReceiptDigest: sha256.Sum256([]byte("verified cache receipt")), ObservedAt: time.Now(), Usage: InvocationUsage{CacheWrite: InvocationMeasure{Value: &zero, Unit: "tokens", Inclusion: "exclusive", Source: "provider_receipt"}}}
}

func TestTerminalSealPreservesConcurrentConfirmation(t *testing.T) {
	s, c, out, stale := settledConfirmationFixture(t)
	ctx := context.Background()
	confirmation := optionalUsageConfirmation(c, out)
	if err := s.recordCallConfirmation(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	if err := s.saveLoop(ctx, &stale); err != nil {
		t.Fatal(err)
	}
	if stale.Budget.InvocationMeterTotal("cache_write").Value == nil {
		t.Fatal("terminal lost newer accounting")
	}
	var raw []byte
	if err := s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var saved LoopResult
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Budget.InvocationMeterTotal("cache_write").Value == nil {
		t.Fatal("sealed summary lost confirmation")
	}
	assertCurrentConfirmationAccount(t, s, c.Run, c.Run)
}

func TestConfirmationFollowsBudgetHeadHandoff(t *testing.T) {
	testConfirmationBudgetHandoff(t, false)
}

func TestRetiredExecutionLateUsageKeepsSuccessorReservation(t *testing.T) {
	testConfirmationBudgetHandoff(t, true)
}

func testConfirmationBudgetHandoff(t *testing.T, retired bool) {
	t.Helper()
	s, c, out, terminal := settledConfirmationFixture(t)
	ctx := context.Background()
	if !retired {
		if err := s.saveLoop(ctx, &terminal); err != nil {
			t.Fatal(err)
		}
	}
	next := preparedBudgetRun(t, s, c, 3, c.Run, retired)
	if _, fresh, err := s.beginLoop(ctx, LoopCommand{Lane: next.Lane, Run: next.Run}); err != nil || !fresh {
		t.Fatal(fresh, err)
	}
	selection, reservationBefore := successorReservationFixture(t, s, next)
	confirmation := optionalUsageConfirmation(c, out)
	e := newTestCodexExecutor(s, fixtureCallObserver{})
	if err := e.ConfirmCall(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	if err := e.ConfirmCall(ctx, confirmation); err != nil {
		t.Fatal("late replay", err)
	}
	foreign := confirmation
	foreign.Run = next.Run
	if err := e.ConfirmCall(ctx, foreign); err == nil {
		t.Fatal("old receipt settled successor reservation")
	}
	var reservationAfter []byte
	if err := s.db.QueryRow(`SELECT receipt FROM studio_call_operations WHERE selection=?`, selection).Scan(&reservationAfter); err != nil || !bytes.Equal(reservationBefore, reservationAfter) {
		t.Fatal("successor reservation changed", err)
	}
	assertLateUsageSource(t, s, c.Run, next.Run, terminal.Budget, out.Invocation.Request.ID)
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	assertCurrentConfirmationAccount(t, reopened, c.Run, next.Run)
	if retired {
		var result []byte
		if err := reopened.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&result); err != nil || len(result) != 0 {
			t.Fatal("retirement fabricated an execution result", err)
		}
	}
}

func successorReservationFixture(t *testing.T, s *Store, next CodexDispatchCommand) (string, []byte) {
	t.Helper()
	selected, reserved, err := s.SelectCall(t.Context(), SelectionCommand{Lane: next.Lane, Run: next.Run, Invocation: next.Request.ID, Dispatch: next.Request.ID + "-http"})
	if err != nil || reserved.Binding.AgentRun != string(next.Run) {
		t.Fatal("successor reservation", reserved, err)
	}
	var raw []byte
	if err := s.db.QueryRow(`SELECT receipt FROM studio_call_operations WHERE selection=?`, selected.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	return selected.ID, raw
}

func assertLateUsageSource(t *testing.T, s *Store, source, next AgentRunID, before *BudgetSummary, invocation string) {
	t.Helper()
	if err := s.transaction(t.Context(), func(tx *sql.Tx) error {
		head, b, err := loadCallBudget(t.Context(), tx, source)
		if err != nil {
			return err
		}
		if head != next || b.Identity != before.Identity || b.Steps != before.Steps {
			t.Fatal("late usage changed account identity, head or cumulative charges")
		}
		if len(b.InvocationSettlements) != 1 || b.InvocationSettlements[0].Invocation != invocation {
			t.Fatal("late usage settled another invocation")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func assertCurrentConfirmationAccount(t *testing.T, s *Store, source, wantHead AgentRunID) {
	t.Helper()
	ctx := context.Background()
	if err := s.transaction(ctx, func(tx *sql.Tx) error {
		head, budget, err := loadCallBudget(ctx, tx, source)
		if err != nil {
			return err
		}
		if head != wantHead || len(budget.SettlementActions) != 1 || len(budget.InvocationSettlements) != 1 {
			t.Fatal("head/action/accounting changed")
		}
		if budget.InvocationMeterTotal("cache_write").Value == nil {
			t.Fatal("late usage contribution missing")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
