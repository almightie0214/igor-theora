package studio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
)

func TestLaterTurnSelectionReasonRetainsInterruptedFence(t *testing.T) {
	for _, reason := range []string{"account_authentication_required", "capacity_wait"} {
		t.Run(reason, func(t *testing.T) { assertLaterSelectionStop(t, reason) })
	}
}

func assertLaterSelectionStop(t *testing.T, reason string) {
	t.Helper()
	s, c, reserve := productionRouteSetup(t, false)
	ctx := context.Background()
	capacityQueries := 0
	reserve.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		capacityQueries++
		if reason == "capacity_wait" && capacityQueries > 1 {
			return SelectionCapacity{Available: false, Used: 2, Capacity: 2}, nil
		}
		return SelectionCapacity{Available: true, Capacity: 2}, nil
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls++; fmt.Fprint(w, codecStream()) }))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
		if reason == "account_authentication_required" {
			_, err := s.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "disconnect-after-turn", ID: c.Prepared.ID, ExpectedRevision: c.Prepared.Revision, Action: "disconnect"})
			return err
		}
		return nil
	}})
	executor.transport.endpoint = server.URL
	r, err := NewAgentExecutor(s, reserve).ExecuteCodex(ctx, LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}, executor)
	if err == nil || r.Outcome != "waiting" || calls != 1 {
		t.Fatal("later failure changed fence or sent again", r.Outcome, calls, err)
	}
	assertLaterSelectionObservation(t, s, c, reason)
}

func assertLaterSelectionObservation(t *testing.T, s *Store, c CodexDispatchCommand, reason string) {
	t.Helper()
	page, err := s.QueryExecution(context.Background(), c.Lane.Room.Project, 0, 100)
	if err != nil || len(page.Runs) != 1 {
		t.Fatal(page, err)
	}
	observed := page.Runs[0].SelectionFailures
	want := RunSelectionObservation{Invocation: fmt.Sprintf("%s-inv-2", c.Run), Reason: reason}
	if !slices.Contains(observed, want) {
		t.Fatal("lost exact later invocation reason", observed)
	}
	var terminal []byte
	if err = s.db.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, c.Run).Scan(&terminal); err != nil || len(terminal) != 0 {
		t.Fatal("diagnostic sealed interrupted loop", err)
	}
}

func TestPreparationReasonFromActualAccountAndCapacity(t *testing.T) {
	for _, reason := range []string{"account_authentication_required", "capacity_wait"} {
		t.Run(reason, func(t *testing.T) {
			s, c, port := productionRouteSetup(t, false)
			ctx := context.Background()
			if reason == "account_authentication_required" {
				if _, err := s.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "disconnect-fixture", ID: c.Prepared.ID, ExpectedRevision: c.Prepared.Revision, Action: "disconnect"}); err != nil {
					t.Fatal(err)
				}
			} else {
				port.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
					return SelectionCapacity{Available: false, Used: 2, Capacity: 2}, nil
				}
			}
			http := newTestCodexExecutor(s, fixtureDispatchPort{})
			result, err := NewAgentExecutor(s, port).ExecuteCodex(ctx, LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}, http)
			if err != nil || result.Outcome != "preparation_unavailable" {
				t.Fatal(result, err)
			}
			view, err := s.ContextHead(ctx, c.Lane, c.Run)
			if err != nil || !slices.Contains(view.PreparationReasons, reason) {
				t.Fatal(view, err)
			}
			page, err := s.QueryExecution(ctx, c.Lane.Room.Project, 0, 100)
			if err != nil || len(page.Runs) != 1 {
				t.Fatal(page, err)
			}
			if !reflect.DeepEqual(page.Runs[0].PreparationReasons, view.PreparationReasons) {
				t.Fatal(page.Runs)
			}
			var intents int
			if err = s.db.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&intents); err != nil || intents != 0 {
				t.Fatal("preparation dispatched", intents, err)
			}
		})
	}
}
