package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

type contextRebaseFixture struct {
	s         *Store
	c         LoopCommand
	port      ReservationPort
	current   *CallExecutionClaim
	executor  *CodexExecutor
	available bool
	calls     int
	head      ContextView
}

func pausedContextRebase(t *testing.T) *contextRebaseFixture {
	t.Helper()
	f := &contextRebaseFixture{available: true}
	f.s, f.c, f.port = automaticRuntime(t, RotationSequential)
	f.current = recoveryClaimFixture(t, f.s, &f.c, &f.port)
	f.port.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{Available: f.available, Capacity: 2}, nil
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls++
		if f.calls == 2 {
			f.available = false
		}
		if f.calls <= 2 {
			fmt.Fprint(w, codecStream())
		} else {
			fmt.Fprint(w, nativeFinalStream())
		}
	}))
	t.Cleanup(server.Close)
	f.executor = newTestCodexExecutor(f.s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	f.executor.transport.endpoint = server.URL
	r, err := NewAgentExecutor(f.s, f.port).ExecuteCodex(context.Background(), f.c, f.executor)
	if !errors.Is(err, ErrRunWaiting) || len(r.Calls) != 2 {
		t.Fatal("pause after rotated context", r.Outcome, err)
	}
	f.head, err = f.s.ContextHead(context.Background(), f.c.Lane, f.c.Run)
	if err != nil {
		t.Fatal(err)
	}
	var first string
	if err := f.s.db.QueryRow(`SELECT view_id FROM studio_context_views WHERE run_id=? ORDER BY rowid LIMIT 1`, f.c.Run).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if first == f.head.ID {
		t.Fatal("fixture did not advance head")
	}
	return f
}

func TestContextRebaseAfterHistoryReplay(t *testing.T) {
	f := pausedContextRebase(t)
	nextRecoveryClaim(&f.c, f.current)
	reopened, err := OpenStore(context.Background(), f.s.db)
	if err != nil {
		t.Fatal(err)
	}
	f.executor.store = reopened
	f.available = true
	r, err := NewAgentExecutor(reopened, f.port).ExecuteCodex(context.Background(), f.c, f.executor)
	if err != nil || r.Outcome != "completed" || f.calls != 3 || len(r.Calls) != 2 {
		t.Fatal("resumed after context rotation", r.Outcome, f.calls, len(r.Calls), err)
	}
	head, err := reopened.ContextHead(context.Background(), f.c.Lane, f.c.Run)
	if err != nil || head.Previous != f.head.ID {
		t.Fatal("new request did not extend latest head", head.Previous, err)
	}
}

func acquiredRebaseComposer(t *testing.T, f *contextRebaseFixture) (*codexCallComposer, SelectionReceipt) {
	t.Helper()
	var raw []byte
	if err := f.s.db.QueryRow(`SELECT request FROM studio_loops WHERE run_id=?`, f.c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	claim := f.c.Claim
	if err := json.Unmarshal(raw, &f.c); err != nil {
		t.Fatal(err)
	}
	f.c.Claim, f.c.cursor = claim, new(int64)
	if _, err := f.s.acquireLoop(context.Background(), f.c); err != nil {
		t.Fatal(err)
	}
	var selected SelectionReceipt
	if err := f.s.db.QueryRow(`SELECT receipt FROM studio_selections WHERE invocation=?`, f.head.Invocation.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &selected); err != nil {
		t.Fatal(err)
	}
	first, err := f.s.DispatchEvidence(context.Background(), f.c.Lane, f.c.Run, string(f.c.Run)+"-inv-1-http")
	if err != nil {
		t.Fatal(err)
	}
	p := &codexCallComposer{agent: NewAgentExecutor(f.s, f.port), command: f.c, mappings: first.OAuth.Mappings}
	return p, selected
}

func replaceRebaseHead(t *testing.T, f *contextRebaseFixture) ContextView {
	t.Helper()
	next := f.head
	next.ID, next.Previous, next.RemainingWork = "", f.head.ID, "concurrent context observation"
	err := f.s.transaction(context.Background(), func(tx *sql.Tx) error {
		if err := saveContextView(context.Background(), tx, &next); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE studio_context_heads SET view_id=? WHERE run_id=?`, next.ID, f.c.Run)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func TestContextRebaseHeadRaceAndOwnerLoss(t *testing.T) {
	for _, lose := range []bool{false, true} {
		t.Run(fmt.Sprint("lose-owner=", lose), func(t *testing.T) { testContextRebaseRace(t, lose) })
	}
}

func testContextRebaseRace(t *testing.T, lose bool) {
	f := pausedContextRebase(t)
	p, selected := acquiredRebaseComposer(t, f)
	guardCalls := 0
	var winner ContextView
	p.agent.reservations.Guard = func(_ context.Context, claim CallExecutionClaim, apply func() error) error {
		guardCalls++
		if guardCalls == 2 {
			winner = replaceRebaseHead(t, f)
			if lose {
				f.current.Epoch++
			}
		}
		if claim != *f.current {
			return ErrConflict
		}
		return apply()
	}
	ctx := p.agent.loopContext(context.Background(), f.c)
	view, err := p.bindLatestCallContext(ctx, selected, *f.head.Invocation)
	if lose {
		if !errors.Is(err, ErrConflict) || guardCalls != 2 {
			t.Fatal("lost owner retried", guardCalls, err)
		}
		return
	}
	if err != nil || guardCalls != 4 || view.ID != winner.ID {
		t.Fatal("head race did not reuse winning preparation", guardCalls, view.ID, err)
	}
	changed := *f.head.Invocation
	changed.Content = append(changed.Content, InvocationContent{ID: "different", Kind: "text", Role: "user", Text: "different request"})
	if _, err := p.bindLatestCallContext(ctx, selected, changed); !errors.Is(err, ErrConflict) {
		t.Fatal("same invocation changed content", err)
	}
}
