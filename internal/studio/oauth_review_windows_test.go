package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOAuthSuccessfulNextCall(t *testing.T) {
	for _, abort := range []bool{false, true} {
		_, s, c := oauthDispatchFixture(t)
		if _, _, err := s.beginLoop(context.Background(), LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}); err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(codecStream())) }))
		e := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error {
			if abort {
				return ErrConflict
			}
			return nil
		}, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
		e.transport.endpoint = server.URL
		out, err := e.Dispatch(context.Background(), c)
		defer server.Close()
		if (err != nil) != abort {
			t.Fatal(err)
		}
		if d := ClassifyDispatchFailure(out); d.ReconciliationRequired {
			t.Fatalf("successful/no-dispatch classified as failure: %+v", d)
		}
		if !abort {
			// Actual source Tools must settle before their history can be replayed.
			turn, err := s.ConsumeInvocationTurn(context.Background(), c.Lane, c.Run, out.Dispatch)
			if err != nil {
				t.Fatal(err)
			}
			c.Request.Content = append(c.Request.Content, turn.Content...)
			c.Mappings = out.Invocation.Mappings
		}
		next := SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: "next", Dispatch: "next"}
		selected, _, err := s.SelectCall(context.Background(), next)
		if err != nil {
			t.Fatal("next selection blocked", err)
		}
		c.Selection, c.Request.ID = selected.ID, next.Invocation
		if _, err = e.Dispatch(context.Background(), c); err != nil {
			t.Fatal("next dispatch blocked", err)
		}
	}
}

func TestOAuthElapsedTelemetryAndReopen(t *testing.T) {
	path, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		b, err := claimRunBudget(ctx, tx, c.Run)
		if err != nil {
			return err
		}
		b.WallMilliseconds = 86400000
		return saveBudget(ctx, tx, c.Run, b)
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(400 * time.Millisecond)
		_, _ = w.Write([]byte(codecStream()))
	}))
	defer server.Close()
	e := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
	e.transport.endpoint = server.URL
	out, err := e.Dispatch(ctx, c)
	if err != nil || out.Invocation.Result.Terminal.Effect != "ended" {
		t.Fatal("elapsed telemetry stopped dispatch", err)
	}
	s.Shutdown()
	if err = s.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, s = openJournal(t, path)
	var raw []byte
	if err = s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, c.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var b BudgetSummary
	if err = json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	if b.WallMilliseconds < 86400400 {
		t.Fatalf("elapsed time lost: %d", b.WallMilliseconds)
	}
	if b.InvocationBudgetStop(c.Request) != "" {
		t.Fatal("elapsed telemetry blocked invocation")
	}
}
