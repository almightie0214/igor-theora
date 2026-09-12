package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func originalPendingHandoff(t *testing.T, handoff bool) (*Store, CodexDispatchCommand, DispatchEvidence, AgentRunID) {
	t.Helper()
	s, c, _ := configuredProductionRoute(t, true, func(a *AdmissionCommand, _ *admittedRoute) {
		a.Budget.WallMilliseconds = &BudgetLimit{Value: 1000, Source: "bounded-probe", Principal: "fixture", Reason: "controlled handoff"}
	})
	ctx := context.Background()
	wire, err := EncodeCodexInvocation(c.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, original, err := s.beginOAuthDispatch(ctx, c, wire)
	if err != nil {
		t.Fatal(err)
	}
	command := LoopCommand{Lane: c.Lane, Run: c.Run}
	raw, _ := json.Marshal(command)
	if _, err := s.db.Exec(`INSERT INTO studio_loops(run_id,request) VALUES(?,?)`, c.Run, raw); err != nil {
		t.Fatal(err)
	}
	confirmation := CallConfirmation{Lane: c.Lane, Run: c.Run, Dispatch: original.Dispatch, RecordID: "termination-before-original", RequestDigest: original.RequestDigest, Source: "provider_receipt", EvidenceReference: "verified-termination", ReceiptDigest: sha256.Sum256([]byte("verified termination")), ObservedAt: time.Now(), Effect: "ended"}
	if err := newTestCodexExecutor(s, fixtureDispatchPort{}).ConfirmCall(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	setM10ParkBudget(t, s, c.Run, "time_limit")
	terminal := LoopResult{Run: c.Run}
	if stopped, err := s.nativeBudgetStop(ctx, command, &terminal); err != nil || !stopped {
		t.Fatal(stopped, err)
	}
	if err := NewAgentExecutor(s, ReservationPort{}).finishNativeLoop(ctx, command, &terminal); err != nil {
		t.Fatal(err)
	}
	if !handoff {
		return s, c, original, c.Run
	}
	next := nativeBudgetRun(t, s, c, 2, c.Run)
	if _, fresh, err := s.beginLoop(ctx, LoopCommand{Lane: next.Lane, Run: next.Run}); err != nil || !fresh {
		t.Fatal(fresh, err)
	}
	return s, c, original, next.Run
}

func TestOriginalResponseFollowsConfirmedBudgetHandoff(t *testing.T) {
	s, c, original, next := originalPendingHandoff(t, true)
	ctx := context.Background()
	var beforeOwner, afterOwner []byte
	var beforeCursor, afterCursor int64
	var beforeWall uint64
	if err := s.transaction(ctx, func(tx *sql.Tx) error {
		_, budget, err := loadCallBudget(ctx, tx, c.Run)
		beforeWall = budget.WallMilliseconds
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT owner,cursor FROM studio_loops WHERE run_id=?`, next).Scan(&beforeOwner, &beforeCursor); err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeCodexInvocation(c.Request, []byte(nativeFinalStream()))
	if err != nil {
		t.Fatal(err)
	}
	if err := captureOAuthResponse(original.OAuth, decoded); err != nil {
		t.Fatal(err)
	}
	original.Status, original.OAuth.WallMilliseconds = 200, 99
	if err := s.saveDispatch(ctx, original); err != nil {
		t.Fatal("late original rejected", err)
	}
	if err := s.saveDispatch(ctx, original); err != nil {
		t.Fatal("original replay rejected", err)
	}
	if err := s.db.QueryRow(`SELECT owner,cursor FROM studio_loops WHERE run_id=?`, next).Scan(&afterOwner, &afterCursor); err != nil {
		t.Fatal(err)
	}
	if string(beforeOwner) != string(afterOwner) || beforeCursor != afterCursor {
		t.Fatal("late evidence changed execution authority")
	}
	assertOriginalHandoffAccounting(t, s, c, next, beforeWall)
	original.OAuth.WallMilliseconds++
	if err := s.saveDispatch(ctx, original); !errors.Is(err, ErrConflict) {
		t.Fatal("original record changed", err)
	}
}

func assertOriginalHandoffAccounting(t *testing.T, s *Store, source CodexDispatchCommand, next AgentRunID, wall uint64) {
	t.Helper()
	ctx := context.Background()
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.transaction(ctx, func(tx *sql.Tx) error {
		head, budget, err := loadCallBudget(ctx, tx, source.Run)
		if err != nil {
			return err
		}
		if head != next || budget.Steps != 1 || len(budget.SettlementActions) != 1 || budget.WallMilliseconds != wall {
			t.Fatal("head or contribution duplicated")
		}
		if budget.InvocationMeterTotal("input").Known != 3 || budget.InvocationMeterTotal("cache_write").Value != nil {
			t.Fatal("usage merge lost known/unknown semantics")
		}
		records, err := callRecords(ctx, tx, source.Request.ID+"-http")
		if err != nil {
			return err
		}
		if len(records) != 2 || records[0].Kind != "response" || records[1].Kind != "confirmation" {
			t.Fatal("original and confirmation history lost")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestOriginalResponseAfterTerminalBeforeHandoff(t *testing.T) {
	s, c, original, head := originalPendingHandoff(t, false)
	ctx := context.Background()
	var wall uint64
	if err := s.transaction(ctx, func(tx *sql.Tx) error {
		_, b, err := loadCallBudget(ctx, tx, c.Run)
		wall = b.WallMilliseconds
		return err
	}); err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeCodexInvocation(c.Request, []byte(nativeFinalStream()))
	if err != nil {
		t.Fatal(err)
	}
	if err := captureOAuthResponse(original.OAuth, decoded); err != nil {
		t.Fatal(err)
	}
	original.Status, original.OAuth.WallMilliseconds = 200, 99
	if err := s.saveDispatch(ctx, original); err != nil {
		t.Fatal(err)
	}
	assertOriginalHandoffAccounting(t, s, c, head, wall)
}
