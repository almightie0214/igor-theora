package studio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestCodexTerminalPersistenceFailureRemainsInterrupted(t *testing.T) {
	s, c, port := productionRouteSetup(t, false)
	_, err := s.db.Exec(`CREATE TRIGGER fixture_reject_terminal BEFORE UPDATE OF result ON studio_loops BEGIN SELECT RAISE(FAIL,'fixture terminal persistence unavailable'); END`)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, nativeFinalStream()) }))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, port)
	r, err := agent.ExecuteCodex(context.Background(), LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}, executor)
	if err == nil || r.Outcome != "waiting" || r.Output != nil {
		t.Fatalf("unpersisted terminal exposed: outcome=%s output=%v err=%v", r.Outcome, r.Output != nil, err)
	}
}

func TestCodexPreparationPersistenceFailureRemainsInterrupted(t *testing.T) {
	s, c, port := productionRouteSetup(t, false, strings.Repeat("large protected objective ", 12000))
	_, err := s.db.Exec(`CREATE TRIGGER fixture_reject_terminal BEFORE UPDATE OF result ON studio_loops BEGIN SELECT RAISE(FAIL,'fixture terminal persistence unavailable'); END`)
	if err != nil {
		t.Fatal(err)
	}
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	agent := NewAgentExecutor(s, port)
	r, err := agent.ExecuteCodex(context.Background(), LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}, executor)
	if err == nil || r.Outcome != "waiting" || r.Output != nil {
		t.Fatalf("unpersisted preparation park exposed: outcome=%s output=%v err=%v", r.Outcome, r.Output != nil, err)
	}
	var result []byte
	if err = s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&result); err != nil || len(result) != 0 {
		t.Fatal("fixture did not retain pending loop", err)
	}
	assertPreparationCompletesAfterFault(t, s, LoopCommand{Lane: c.Lane, Run: c.Run}, string(ContextCapacityExceeded))
}

func TestCodexBudgetPreparationRecoversCheckpointOnlyState(t *testing.T) {
	s, base, port := productionRouteSetup(t, false)
	c := budgetRun(t, s, LoopCommand{Lane: base.Lane, Run: base.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}, BudgetSnapshot{Source: "probe", MaxSteps: &BudgetLimit{Value: 0, Source: "probe", Principal: "operator", Reason: "zero-step probe"}})
	_, err := s.db.Exec(`CREATE TRIGGER fixture_reject_terminal BEFORE UPDATE OF result ON studio_loops BEGIN SELECT RAISE(FAIL,'fixture terminal persistence unavailable'); END`)
	if err != nil {
		t.Fatal(err)
	}
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	r, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, executor)
	if err == nil || r.Outcome != "waiting" {
		t.Fatal("fault did not interrupt", err)
	}
	assertPreparationCompletesAfterFault(t, s, c, "budget_exhausted")
}

func assertPreparationCompletesAfterFault(t *testing.T, s *Store, c LoopCommand, outcome string) {
	t.Helper()
	ctx := context.Background()
	view, err := s.ContextHead(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.ProgressCheckpoint(ctx, c.Lane, c.Run, 0)
	if err != nil {
		t.Fatal("missing partial checkpoint", err)
	}
	if _, err = s.db.Exec(`DROP TRIGGER fixture_reject_terminal`); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	agent := NewAgentExecutor(reopened, ReservationPort{})
	r, err := agent.CompleteContextPark(ctx, c.Lane, c.Run, view.ID)
	if err != nil || r.Outcome != outcome {
		t.Fatalf("checkpoint-only recovery failed: outcome=%s err=%v", r.Outcome, err)
	}
	assertPreparationEvidence(t, reopened, c, before, view)
	replay, err := agent.CompleteContextPark(ctx, c.Lane, c.Run, view.ID)
	if err != nil || !reflect.DeepEqual(r, replay) {
		t.Fatal("completed replay changed", err)
	}
}

func assertPreparationEvidence(t *testing.T, s *Store, c LoopCommand, before ProgressCheckpoint, view ContextView) {
	t.Helper()
	ctx := context.Background()
	after, err := s.ProgressCheckpoint(ctx, c.Lane, c.Run, 0)
	if err != nil || after != before {
		t.Fatal("original checkpoint changed", err)
	}
	stored, err := s.ContextHead(ctx, c.Lane, c.Run)
	if err != nil || !reflect.DeepEqual(stored.Rejected, view.Rejected) {
		t.Fatal("original no-send receipt changed", err)
	}
	var checkpoints, intents int
	if err = s.db.QueryRow(`SELECT (SELECT count(*) FROM studio_progress WHERE run_id=?),(SELECT count(*) FROM studio_http_intents WHERE run_id=?)`, c.Run, c.Run).Scan(&checkpoints, &intents); err != nil || checkpoints != 1 || intents != 0 {
		t.Fatal("recovery changed history", err)
	}
	changed := before
	changed.Signal += "-changed"
	if err = s.savePreparationProgress(ctx, c.Lane, c.Run, changed); !errors.Is(err, ErrConflict) {
		t.Fatal("conflicting checkpoint accepted", err)
	}
	after, err = s.ProgressCheckpoint(ctx, c.Lane, c.Run, 0)
	if err != nil || after != before {
		t.Fatal("conflict rewrote original checkpoint", err)
	}
}
