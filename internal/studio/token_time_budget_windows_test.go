package studio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestTokenTimeBudgetAdmissionAndPaidReplay(t *testing.T) {
	for _, phase := range []string{"fresh", "assessment", "response"} {
		t.Run(phase, func(t *testing.T) { testTokenTimeBudget(t, phase) })
	}
}

func testTokenTimeBudget(t *testing.T, phase string) {
	s, c, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, route *admittedRoute) {
		tokenPolicyFixture(t, c, route)
		c.Budget.WallMilliseconds = &BudgetLimit{Value: 60000, Source: "fixture", Principal: "operator", Reason: "explicit time-budget boundary probe"}
	})
	ledger := tokenCheckpointLedger{}
	if phase == "assessment" {
		ledger.fault = "before"
	}
	workers, supervisors := 0, 0
	expired := false
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 2}, AllocationPort: &TokenAllocationPort{
		Read: func(ctx context.Context, account string, policy budgetplan.Policy) (budgetplan.Allocation, error) {
			if phase == "fresh" && workers == 2 && !expired {
				expired = true
				if err := s.recordCodexElapsed(ctx, c.Run, 60000); err != nil {
					return budgetplan.Allocation{}, err
				}
			}
			return ledger.read(ctx, account, policy)
		}, Grant: ledger.grant,
	}}
	original := s
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, supervisor := readTokenRequest(r)
		if supervisor {
			supervisors++
			if phase == "response" && supervisors == 2 {
				injectTimeAssessmentFault(t, original)
			}
			fmt.Fprint(w, tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 10, state: "complete"}, supervisors)))
			return
		}
		workers++
		if workers == 1 {
			fmt.Fprint(w, codecStream())
		} else {
			fmt.Fprint(w, nativeFinalStream())
		}
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, reserve).ExecuteCodex(context.Background(), command, httpExecutor)
	if phase != "fresh" {
		if !errors.Is(err, ErrRunWaiting) {
			t.Fatal("missing interrupted assessment", err)
		}
		if phase == "response" {
			if _, err := s.db.Exec(`DROP TRIGGER fixture_time_assessment_fault`); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.recordCodexElapsed(context.Background(), c.Run, 60000); err != nil {
			t.Fatal(err)
		}
		s, err = OpenStore(context.Background(), s.db)
		if err != nil {
			t.Fatal(err)
		}
		httpExecutor.store = s
		result, err = NewAgentExecutor(s, reserve).ExecuteCodex(context.Background(), command, httpExecutor)
	}
	assertTimeAssessmentOutcome(t, phase, result, err, workers, supervisors, len(ledger.grants))
}

func injectTimeAssessmentFault(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.db.Exec(`CREATE TRIGGER fixture_time_assessment_fault BEFORE INSERT ON studio_token_results BEGIN SELECT RAISE(ABORT,'fixture paid response before assessment storage'); END`); err != nil {
		t.Error(err)
	}
}

func assertTimeAssessmentOutcome(t *testing.T, phase string, result LoopResult, err error, workers, supervisors, grants int) {
	t.Helper()
	if err != nil || workers != 2 {
		t.Fatal(result.Outcome, workers, err)
	}
	if phase == "fresh" {
		assertTokenStop(t, result, "time_limit")
		if supervisors != 1 || grants != 1 {
			t.Fatal(supervisors, grants)
		}
		return
	}
	if result.Outcome != "completed" || result.Output == nil || supervisors != 2 || grants != 2 {
		t.Fatal(result.Outcome, supervisors, grants)
	}
}

func TestTokenSupervisionHonorsZeroTimeBudgetBeforeReservation(t *testing.T) {
	s, c, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, route *admittedRoute) {
		tokenPolicyFixture(t, c, route)
		c.Budget.WallMilliseconds = &BudgetLimit{Value: 0, Source: "fixture", Principal: "operator", Reason: "zero-time admission probe"}
	})
	reserve.Reserve = func(context.Context, CallBinding, CallExecutionClaim) (ReservationResult, error) {
		t.Fatal("reserved with exhausted explicit time budget")
		return ReservationResult{}, nil
	}
	result, err := NewAgentExecutor(s, reserve).ExecuteCodex(context.Background(), LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 2}}, newTestCodexExecutor(s, fixtureDispatchPort{}))
	if err != nil {
		t.Fatal(err)
	}
	assertTokenStop(t, result, "time_limit")
}
