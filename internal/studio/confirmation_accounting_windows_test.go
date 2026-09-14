package studio

import (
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
	e := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }})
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
	s, c, out, terminal := settledConfirmationFixture(t)
	ctx := context.Background()
	if err := s.saveLoop(ctx, &terminal); err != nil {
		t.Fatal(err)
	}
	next := preparedBudgetRun(t, s, c, 3, c.Run)
	if _, fresh, err := s.beginLoop(ctx, LoopCommand{Lane: next.Lane, Run: next.Run}); err != nil || !fresh {
		t.Fatal(fresh, err)
	}
	confirmation := optionalUsageConfirmation(c, out)
	e := newTestCodexExecutor(s, fixtureDispatchPort{})
	if err := e.ConfirmCall(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	if err := e.ConfirmCall(ctx, confirmation); err != nil {
		t.Fatal("late replay", err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	assertCurrentConfirmationAccount(t, reopened, c.Run, next.Run)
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
